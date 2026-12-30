package main

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"slices"
	"testing"

	"file-vault/src/db"
)

const unsupportedBody = `{"result":"error","message":"Only pictures and PDF files can be stored."}`

// UP11, which replaces TC2: the name does not matter.
func TestUploadTypeFromContent(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ name, fileName, content, want string }{
		{"JPEG", "x.txt", "\xff\xd8\xff\xe0\x00\x10JFIF\x00", "image/jpeg"},
		{"JPEG from a phone", "x.pdf", "\xff\xd8\xff\xe1\x00\x10Exif\x00\x00", "image/jpeg"},
		{"PNG", "x.jpg", "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR", "image/png"},
		{"GIF87a", "x.html", "GIF87a\x01\x00\x01\x00", "image/gif"},
		{"GIF89a", "x", "GIF89a\x01\x00\x01\x00", "image/gif"},
		{"WebP", "x.svg", "RIFF\x24\x00\x00\x00WEBPVP8 \x18\x00\x00\x00", "image/webp"},
		{"HEIC", "x.mp4", "\x00\x00\x00\x18ftypheic\x00\x00\x00\x00mif1heic", "image/heic"},
		{"HEIF mif1", "x.txt", "\x00\x00\x00\x18ftypmif1\x00\x00\x00\x00mif1heic", "image/heic"},
		{"PDF", "x.txt", "%PDF-1.7\n%\xe2\xe3\xcf\xd3\n", "application/pdf"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			b := newBackend()
			assertJSON(t, upload(t, b, test.fileName, []byte(test.content)),
				200, `{"result":"success","id":42}`)
			if len(b.files) != 1 {
				t.Fatalf("rows = %+v, want one", b.files)
			}
			if got := b.files[0]; got.Type != test.want || got.Name != test.fileName {
				t.Errorf("stored %q of type %q, want %q of type %q",
					got.Name, got.Type, test.fileName, test.want)
			}
			if got := b.objects[b.files[0].UUID]; string(got) != test.content {
				t.Errorf("stored content = %q, want %q", got, test.content)
			}
		})
	}
}

// UP12, TC2
func TestUploadUnsupportedType(t *testing.T) {
	t.Parallel()
	const (
		html = "<!DOCTYPE html><html><script>alert(1)</script></html>"
		svg  = `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`
	)
	for _, test := range []struct{ name, fileName, partType, content string }{
		{"empty", "receipt.pdf", "application/pdf", ""},
		{"one letter", "r.pdf", "application/pdf", "x"},
		{"plain text", "receipt.txt", "text/plain", "just some text"},
		{"HTML", "receipt.pdf", "application/octet-stream", html},
		{"HTML sent as PDF", "receipt.html", "application/pdf", html},
		{"SVG", "receipt.png", "image/png", svg},
		{"SVG with a prolog", "receipt.png", "image/png", `<?xml version="1.0"?>` + svg},
		{"ZIP", "receipt.pdf", "application/pdf", "PK\x03\x04\x14\x00\x00\x00\x08\x00"},
		{"MP4", "receipt.heic", "image/heic", "\x00\x00\x00\x18ftypisom\x00\x00\x02\x00isommp42"},
		{"AVIF", "receipt.heic", "image/heic", "\x00\x00\x00\x18ftypavif\x00\x00\x00\x00avifmif1"},
		{"WAVE", "receipt.webp", "image/webp", "RIFF\x24\x00\x00\x00WAVEfmt \x10\x00\x00\x00"},
		{"truncated PDF", "receipt.pdf", "application/pdf", "%PD"},
		{"truncated JPEG", "receipt.jpg", "image/jpeg", "\xff\xd8"},
		{"truncated RIFF", "receipt.webp", "image/webp", "RIFF"},
		{"truncated ftyp", "receipt.heic", "image/heic", "\x00\x00\x00\x18ftyp"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var body bytes.Buffer
			writer := multipart.NewWriter(&body)
			part, err := writer.CreatePart(textproto.MIMEHeader{
				"Content-Disposition": {`form-data; name="file_obj"; filename="` + test.fileName + `"`},
				"Content-Type":        {test.partType},
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := part.Write([]byte(test.content)); err != nil {
				t.Fatal(err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			b := newBackend()
			response := send(b,
				postRequest(uploadPath(test.fileName), writer.FormDataContentType(), body.Bytes()))
			assertJSON(t, response, 415, unsupportedBody)
			assertCalls(t, b)
		})
	}
}

// UP12: an upload's buffer has room to spare, which would hide a read past the end of its content.
func TestDetectTypeOfTruncatedContent(t *testing.T) {
	t.Parallel()
	const start = "\x00\x00\x00\x18ftypheic"
	for length := range len(start) {
		content := slices.Clip([]byte(start)[:length])
		if got, ok := detectType(content); ok {
			t.Errorf("%q was accepted as %s", content, got)
		}
	}
}

// UP13: a browser must never show a stored file as a page of this site.
func TestDownloadHidesType(t *testing.T) {
	t.Parallel()
	for _, file := range []db.File{
		{ID: 7, OwnerID: 3, Name: "photo.png", UUID: testUUID, Type: "image/png"},
		{ID: 7, OwnerID: 3, Name: "old.html", UUID: testUUID, Type: "text/html"},
	} {
		t.Run(file.Type, func(t *testing.T) {
			t.Parallel()
			response := call(newBackend(file), http.MethodGet, "/file?id=7")
			if response.Code != 200 {
				t.Errorf("status = %d, want 200", response.Code)
			}
			if got := response.Header().Get("Content-Type"); got != "application/octet-stream" {
				t.Errorf("Content-Type = %q, want application/octet-stream", got)
			}
			assertAttachment(t, response.Header(), file.Name)
		})
	}
}
