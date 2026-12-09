package upstream

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// HTTPSolver calls the ddddocr-fastapi service using a separate HTTP client.
type HTTPSolver struct {
	endpoint string
	client   *http.Client
}

func NewHTTPSolver(baseURL string, timeout time.Duration) (*HTTPSolver, error) {
	u, err := url.Parse(baseURL)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(baseURL, "#") {
		return nil, errors.New("OCR_BASE_URL must be an HTTP(S) base URL without credentials, query or fragment")
	}
	if timeout <= 0 {
		return nil, errors.New("OCR_TIMEOUT must be positive")
	}
	return &HTTPSolver{
		endpoint: u.JoinPath("ocr").String(),
		client: &http.Client{
			Timeout: timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

var captchaText = regexp.MustCompile(`^[A-Za-z0-9]{4}$`)

func (s *HTTPSolver) Solve(ctx context.Context, image []byte) (string, error) {
	form := url.Values{"image": {base64.StdEncoding.EncodeToString(image)}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", &Error{Kind: OCRUnavailable, Operation: "ocr_http"}
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := s.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", &Error{Kind: OCRUnavailable, Operation: "ocr_http"}
	}
	defer res.Body.Close()
	failure := &Error{Kind: OCRUnavailable, Operation: "ocr_http", Status: res.StatusCode}
	if res.StatusCode != http.StatusOK {
		return "", failure
	}

	const maxResponseSize = 16 * 1024
	body, err := io.ReadAll(io.LimitReader(res.Body, maxResponseSize+1))
	if err != nil || len(body) > maxResponseSize {
		return "", failure
	}
	var response struct {
		Code int     `json:"code"`
		Data *string `json:"data"`
	}
	if err := json.Unmarshal(body, &response); err != nil || response.Code != 200 || response.Data == nil {
		return "", failure
	}
	answer := strings.TrimSpace(*response.Data)
	if !captchaText.MatchString(answer) {
		return "", &Error{Kind: CaptchaUnreadable, Operation: "ocr_http"}
	}
	return answer, nil
}
