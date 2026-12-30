package httpapi

import (
	"errors"
	"net/http"
	"net/url"
)

// FormError says how to answer a request whose form could not be read. The service writes it,
// because each one has its own shape for error responses.
type FormError struct {
	Status  int
	Message string
}

// ParseForm reads a urlencoded or multipart body of at most maxBytes into r.PostForm. It returns
// nil on success.
func ParseForm(w http.ResponseWriter, r *http.Request, maxBytes int64) *FormError {
	LimitBody(w, r, maxBytes)
	err := parseForm(r, maxBytes)
	if err == nil {
		return nil
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return &FormError{http.StatusRequestEntityTooLarge, "Request body is too large."}
	}
	return &FormError{http.StatusBadRequest, "Request body could not be parsed."}
}

// LimitBody makes reading more than maxBytes of the body fail with an *http.MaxBytesError, and the
// connection close after the response. Use it instead of http.MaxBytesReader, which closes the
// connection only if it is given the server's own writer and not one that middleware put around it.
func LimitBody(w http.ResponseWriter, r *http.Request, maxBytes int64) {
	for {
		wrapper, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			break
		}
		w = wrapper.Unwrap()
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
}

// parseForm does not rely on ParseMultipartForm alone, because it hides the errors of a
// urlencoded body.
func parseForm(r *http.Request, maxMemory int64) error {
	if err := r.ParseForm(); err != nil {
		return err
	}
	if err := r.ParseMultipartForm(maxMemory); err != nil && !errors.Is(err, http.ErrNotMultipart) {
		return err
	}
	return nil
}

// LastValue returns the last value of a repeated field, as FastAPI does, or "" if there is none.
func LastValue(values url.Values, name string) string {
	all := values[name]
	if len(all) == 0 {
		return ""
	}
	return all[len(all)-1]
}
