package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// UP7, TC4, TC26: the owner comes from the token, whatever owner_id says.
func TestUploadIgnoresOwnerID(t *testing.T) {
	t.Parallel()
	const path = "/file?name=receipt.pdf"
	for _, test := range []struct{ name, path, field string }{
		{"absent", path, ""},
		{"in the query", path + "&owner_id=4", ""},
		{"in the form", path, "4"},
		{"in both", path + "&owner_id=4", "4"},
		{"not a number", path + "&owner_id=x", "x"},
		{"2^31", path + "&owner_id=2147483648", "2147483648"},
		{"wraps to 7", path + "&owner_id=4294967303", ""},
		{"below range", path + "&owner_id=-2147483649", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var fields [][2]string
			if test.field != "" {
				fields = append(fields, [2]string{"owner_id", test.field})
			}
			contentType, body := multipartBody(t, []byte(pdfContent), fields...)
			b := newBackend()
			assertJSON(t, send(b, postRequest(test.path, contentType, body)),
				200, `{"result":"success","id":42}`)
			if len(b.files) != 1 || b.files[0].OwnerID != 3 {
				t.Errorf("rows = %+v, want one of owner 3", b.files)
			}
		})
	}
}

// UP8
func TestGetOtherUsersFile(t *testing.T) {
	t.Parallel()
	for _, endpoint := range [][2]string{{"GET", "/file"}, {"HEAD", "/file"}, {"GET", "/file/data"}} {
		t.Run(endpoint[0]+endpoint[1], func(t *testing.T) {
			t.Parallel()
			b := newBackend(row7())
			handler := newHandler(b)
			sendAs4 := func(id string) *httptest.ResponseRecorder {
				return serve(handler, as("4", httptest.NewRequest(endpoint[0], endpoint[1]+"?id="+id, nil)))
			}
			other, unknown := sendAs4("7"), sendAs4("99")
			if other.Code != 404 || unknown.Code != 404 {
				t.Errorf("status = %d and %d for an unknown id, want 404", other.Code, unknown.Code)
			}
			want := strings.ReplaceAll(unknown.Body.String(), "99", "7")
			if got := other.Body.String(); got != want {
				t.Errorf("body = %s, want %s as for an unknown id", got, want)
			}
			if _, ok := other.Header()["Content-Disposition"]; ok {
				t.Error("the response has a Content-Disposition")
			}
			var everything strings.Builder
			if err := other.Header().Write(&everything); err != nil {
				t.Fatal(err)
			}
			everything.WriteString(other.Body.String())
			for _, secret := range []string{"receipt.pdf", testUUID} {
				if strings.Contains(everything.String(), secret) {
					t.Errorf("the response contains %q", secret)
				}
			}
			// The storage was not called.
			assertCalls(t, b, "GetFile 7 of 4", "GetFile 99 of 4")
		})
	}
}

// UP9
func TestDeleteOtherUsersFile(t *testing.T) {
	t.Parallel()
	b := newBackend(row7())
	handler := newHandler(b)
	response := serve(handler, as("4", httptest.NewRequest(http.MethodDelete, "/file?id=7", nil)))
	assertJSON(t, response, 200, `{"result":"error","message":"File with id 7 not found."}`)
	assertCalls(t, b, "GetFile 7 of 4")

	response = serve(handler, as("3", httptest.NewRequest(http.MethodGet, "/file?id=7", nil)))
	if response.Code != 200 || response.Body.String() != testContent {
		t.Errorf("the owner got %d %q, want 200 %q", response.Code, response.Body, testContent)
	}
}

// UP10: one handler serves every user, so a remembered owner is noticed.
func TestListOnlyOwnFiles(t *testing.T) {
	t.Parallel()
	const row8JSON = `{"id":8,"owner_id":4,"name":"b.png","size":9,"uuid":"other-uuid",
		"type":"image/png","created_at":null}`
	handler := newHandler(newBackend(row7(), row8()))
	for _, test := range []struct{ user, query, want string }{
		{"3", "", `[` + row7JSON + `]`},
		{"4", "", `[` + row8JSON + `]`},
		{"5", "", `[]`},
		{"3", "?owner_id=4", `[` + row7JSON + `]`},
	} {
		request := httptest.NewRequest(http.MethodGet, "/files/data/all"+test.query, nil)
		assertJSON(t, serve(handler, as(test.user, request)), 200, test.want)
	}
}
