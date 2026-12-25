package credential

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/projectious-work/ainfra/internal/security"
)

// webRequest is one repeatable request to a cloud service.
type webRequest struct {
	method, url string
	header      map[string]string
	body        string
}

// send performs one request with at most two repetitions after a connection
// error or a server error. Errors never contain a response body, because it
// could repeat a credential.
func send(ctx context.Context, client *http.Client, request webRequest) ([]byte, error) {
	var last error
	for attempt := range baoAttempts {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, errors.New("the request was cancelled")
			case <-time.After(time.Duration(attempt) * 250 * time.Millisecond):
			}
		}
		contents, retry, err := sendOnce(ctx, client, request)
		if err == nil {
			return contents, nil
		}
		last = err
		if !retry || ctx.Err() != nil {
			break
		}
	}
	return nil, last
}

func sendOnce(ctx context.Context, client *http.Client, request webRequest) ([]byte, bool, error) {
	limited, cancel := context.WithTimeout(ctx, baoRequestTimeout)
	defer cancel()
	prepared, err := http.NewRequestWithContext(limited, request.method, request.url, strings.NewReader(request.body))
	if err != nil {
		return nil, false, errors.New("the request cannot be built")
	}
	for name, value := range request.header {
		prepared.Header.Set(name, value)
	}
	answer, err := client.Do(prepared)
	if err != nil {
		var certificate *tls.CertificateVerificationError
		if errors.As(err, &certificate) {
			return nil, false, errors.New("the server certificate is not trusted")
		}
		return nil, true, errors.New("the server did not answer")
	}
	contents, readErr := io.ReadAll(io.LimitReader(answer.Body, maximumResponse+1))
	_ = answer.Body.Close()
	switch {
	case answer.StatusCode >= 500:
		return nil, true, fmt.Errorf("the server answered with status %d", answer.StatusCode)
	case answer.StatusCode != http.StatusOK:
		return nil, false, fmt.Errorf("the server answered with status %d", answer.StatusCode)
	case readErr != nil:
		return nil, true, errors.New("the answer was incomplete")
	case len(contents) > maximumResponse:
		return nil, false, errors.New("the answer is too large")
	}
	return contents, false, nil
}

// readIdentityToken reads the OpenID Connect token that proves the identity of
// the machine or job to a cloud provider.
func readIdentityToken(path string, redactor *security.Redactor) (string, error) {
	contents, err := readFile(path, maximumTokenFile, false)
	if err != nil {
		return "", err
	}
	token := strings.TrimSpace(string(contents))
	redactor.Add(token)
	if !headerSafe(token) {
		return "", errors.New("the JWT file contains no usable token")
	}
	return token, nil
}
