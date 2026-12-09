package upstream

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHTTPSolverFastAPIContract(t *testing.T) {
	image := []byte{0xff, 0xd8, 0xff, 0x00}
	for _, tc := range []struct {
		name, response string
		status         int
		wantErr        Kind
	}{
		{"recognized", `{"code":200,"data":"aB42","message":"Success"}`, 200, ""},
		{"unreadable", `{"code":200,"data":"a2"}`, 200, CaptchaUnreadable},
		{"service error in HTTP 200", `{"code":500,"data":null}`, 200, OCRUnavailable},
		{"http error", `{"code":200,"data":"aB42"}`, 503, OCRUnavailable},
		{"redirect", ``, 307, OCRUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/service/ocr" || r.Header.Get("Cookie") != "" {
					t.Errorf("unexpected OCR request method, path or headers")
				}
				if err := r.ParseForm(); err != nil {
					t.Errorf("parse OCR form: %v", err)
				}
				if len(r.PostForm) != 1 || r.PostForm.Get("image") != base64.StdEncoding.EncodeToString(image) {
					t.Error("OCR form must contain only the encoded image")
				}
				if tc.status == 307 {
					w.Header().Set("Location", "/unexpected")
				}
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.response)
			}))
			defer server.Close()
			solver, err := NewHTTPSolver(server.URL+"/service/", time.Second)
			if err != nil {
				t.Fatal(err)
			}
			answer, err := solver.Solve(context.Background(), image)
			if tc.wantErr == "" {
				if err != nil || answer != "aB42" {
					t.Fatalf("answer=%q, err=%v", answer, err)
				}
			} else if !IsKind(err, tc.wantErr) {
				t.Fatalf("error=%v, want %s", err, tc.wantErr)
			}
		})
	}
}
