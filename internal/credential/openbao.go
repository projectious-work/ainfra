package credential

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/projectious-work/ainfra/internal/security"
)

const (
	baoRequestTimeout = 10 * time.Second
	baoAttempts       = 3
	maximumResponse   = 8 << 20
)

// baoSession is one authenticated use of OpenBao or HashiCorp Vault, whose
// operations are equal here: one login, one read, and at
// most one lease.
type baoSession struct {
	name    string
	profile Profile
	http    *http.Client
	token   string
	owned   bool

	entityID       string
	policies       []string
	tokenRenewable bool
	tokenDeadline  time.Time // zero means no expiry

	data           map[string]any
	version        string
	leaseID        string
	leaseRenewable bool
	leaseDeadline  time.Time
}

// openBao authenticates and, when read is set, reads the secret. A returned
// session can be partial; the caller closes it also after a failure.
func openBao(ctx context.Context, name string, profile Profile, read bool,
	redactor *security.Redactor,
) (*baoSession, error) {
	session := &baoSession{name: name, profile: profile}
	client, err := baoClient(profile)
	if err != nil {
		return session, fileFailure(name, err)
	}
	session.http = client
	if err := session.authenticate(ctx, redactor); err != nil {
		return session, fileFailure(name, err)
	}
	if err := session.lookup(ctx); err != nil {
		return session, acquisition(name, err)
	}
	if !read {
		return session, nil
	}
	if err := session.read(ctx); err != nil {
		return session, acquisition(name, err)
	}
	return session, nil
}

func baoClient(profile Profile) (*http.Client, error) {
	settings := &tls.Config{MinVersion: tls.VersionTLS12}
	if profile.CAFile != "" {
		contents, err := readFile(profile.CAFile, maximumCAFile, false)
		if err != nil {
			return nil, err
		}
		settings.RootCAs = x509.NewCertPool()
		if !settings.RootCAs.AppendCertsFromPEM(contents) {
			return nil, errors.New("caFile contains no certificate")
		}
	}
	return &http.Client{
		Transport: &http.Transport{Proxy: nil, TLSClientConfig: settings,
			DialContext:         (&net.Dialer{Timeout: baoRequestTimeout}).DialContext,
			TLSHandshakeTimeout: baoRequestTimeout, ForceAttemptHTTP2: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, nil
}

func (session *baoSession) authenticate(ctx context.Context, redactor *security.Redactor) error {
	auth := session.profile.Auth
	if auth.Method == authTokenFile {
		contents, err := readFile(auth.TokenFile, maximumTokenFile, true)
		if err != nil {
			return err
		}
		token := strings.TrimSpace(string(contents))
		redactor.Add(token)
		if !headerSafe(token) {
			return errors.New("the token file contains no usable token")
		}
		session.token = token
		return nil
	}
	contents, err := readFile(auth.JWTFile, maximumTokenFile, false)
	if err != nil {
		return err
	}
	jwt := strings.TrimSpace(string(contents))
	redactor.Add(jwt)
	if jwt == "" {
		return errors.New("the JWT file is empty")
	}
	var response struct {
		Auth struct {
			ClientToken string `json:"client_token"`
			TokenType   string `json:"token_type"`
		} `json:"auth"`
	}
	if err := session.call(ctx, http.MethodPost, "auth/"+auth.Mount+"/login",
		map[string]any{"role": auth.Role, "jwt": jwt}, &response); err != nil {
		return fmt.Errorf("the login failed: %w", err)
	}
	redactor.Add(response.Auth.ClientToken)
	if !headerSafe(response.Auth.ClientToken) {
		return errors.New("the login returned no usable token")
	}
	session.token = response.Auth.ClientToken
	if response.Auth.TokenType == "batch" {
		return errors.New("the login returned a batch token, which cannot be revoked")
	}
	session.owned = true
	return nil
}

func headerSafe(token string) bool {
	if token == "" {
		return false
	}
	for _, character := range []byte(token) {
		if character <= ' ' || character > '~' {
			return false
		}
	}
	return true
}

func (session *baoSession) lookup(ctx context.Context) error {
	var response struct {
		Data *struct {
			EntityID         string      `json:"entity_id"`
			Policies         []string    `json:"policies"`
			IdentityPolicies []string    `json:"identity_policies"`
			TTL              json.Number `json:"ttl"`
			Renewable        bool        `json:"renewable"`
		} `json:"data"`
	}
	started := time.Now()
	if err := session.call(ctx, http.MethodGet, "auth/token/lookup-self", nil, &response); err != nil {
		return fmt.Errorf("the token lookup failed: %w", err)
	}
	if response.Data == nil {
		return errors.New("the token lookup returned no data")
	}
	seconds, err := lifetimeSeconds(response.Data.TTL)
	if err != nil {
		return err
	}
	session.entityID = response.Data.EntityID
	session.policies = sortedUnion(response.Data.Policies, response.Data.IdentityPolicies)
	session.tokenRenewable = response.Data.Renewable
	session.tokenDeadline = time.Time{}
	if seconds > 0 {
		session.tokenDeadline = started.Add(seconds)
	}
	return nil
}

func lifetimeSeconds(value json.Number) (time.Duration, error) {
	if value == "" {
		return 0, nil
	}
	seconds, err := strconv.ParseInt(value.String(), 10, 64)
	if err != nil || seconds < 0 || seconds > 1<<32 {
		return 0, errors.New("the lifetime in the response is invalid")
	}
	return time.Duration(seconds) * time.Second, nil
}

func (session *baoSession) read(ctx context.Context) error {
	profile := session.profile
	if profile.Engine == engineKV {
		var response struct {
			Data struct {
				Data     map[string]any `json:"data"`
				Metadata struct {
					Version json.Number `json:"version"`
				} `json:"metadata"`
			} `json:"data"`
		}
		if err := session.call(ctx, http.MethodGet, profile.Mount+"/data/"+profile.Path, nil, &response); err != nil {
			return fmt.Errorf("the secret could not be read: %w", err)
		}
		version, err := strconv.ParseUint(response.Data.Metadata.Version.String(), 10, 63)
		if err != nil || version == 0 {
			return errors.New("the secret has no version")
		}
		session.data, session.version = response.Data.Data, strconv.FormatUint(version, 10)
		return nil
	}
	var response struct {
		LeaseID       string         `json:"lease_id"`
		LeaseDuration json.Number    `json:"lease_duration"`
		Renewable     bool           `json:"renewable"`
		Data          map[string]any `json:"data"`
	}
	started := time.Now()
	if err := session.call(ctx, http.MethodGet, profile.Mount+"/"+profile.Path, nil, &response); err != nil {
		return fmt.Errorf("the dynamic secret could not be read: %w", err)
	}
	duration, err := lifetimeSeconds(response.LeaseDuration)
	session.leaseID, session.leaseRenewable = response.LeaseID, response.Renewable
	if err != nil || response.LeaseID == "" || duration == 0 {
		return errors.New("the path returned no lease, so it is not a dynamic secret")
	}
	session.data = response.Data
	session.leaseDeadline = started.Add(duration)
	return nil
}

// remaining returns the shorter lifetime of lease and token.
func (session *baoSession) remaining() time.Duration {
	remaining := time.Until(session.leaseDeadline)
	if !session.tokenDeadline.IsZero() {
		remaining = min(remaining, time.Until(session.tokenDeadline))
	}
	return remaining
}

// refresh extends what ainfra may extend and re-reads the lifetime of a token
// that another program owns.
func (session *baoSession) refresh(ctx context.Context) error {
	var tokenErr, leaseErr error
	switch {
	case !session.owned:
		tokenErr = session.lookup(ctx)
	case session.tokenRenewable && !session.tokenDeadline.IsZero():
		var response struct {
			Auth struct {
				LeaseDuration json.Number `json:"lease_duration"`
			} `json:"auth"`
		}
		started := time.Now()
		tokenErr = session.call(ctx, http.MethodPost, "auth/token/renew-self", map[string]any{}, &response)
		if tokenErr == nil {
			var duration time.Duration
			if duration, tokenErr = lifetimeSeconds(response.Auth.LeaseDuration); tokenErr == nil && duration > 0 {
				session.tokenDeadline = started.Add(duration)
			}
		}
	}
	if session.leaseRenewable {
		var response struct {
			LeaseDuration json.Number `json:"lease_duration"`
		}
		started := time.Now()
		leaseErr = session.call(ctx, http.MethodPost, "sys/leases/renew",
			map[string]any{"lease_id": session.leaseID}, &response)
		if leaseErr == nil {
			var duration time.Duration
			if duration, leaseErr = lifetimeSeconds(response.LeaseDuration); leaseErr == nil {
				session.leaseDeadline = started.Add(duration)
			}
		}
	}
	return errors.Join(tokenErr, leaseErr)
}

// close revokes what ainfra obtained. Revoking an own token also revokes the
// leases of that token.
func (session *baoSession) close(ctx context.Context) error {
	if session.http == nil {
		return nil
	}
	defer session.http.CloseIdleConnections()
	var err error
	switch {
	case session.owned:
		err = session.call(ctx, http.MethodPost, "auth/token/revoke-self", map[string]any{}, nil)
	case session.leaseID != "":
		err = session.call(ctx, http.MethodPost, "sys/leases/revoke",
			map[string]any{"lease_id": session.leaseID, "sync": true}, nil)
	}
	session.owned, session.leaseID = false, ""
	if err != nil {
		return fail(CodeCleanup, "credential profile %q: the token or lease could not be revoked", session.name)
	}
	return nil
}

func (session *baoSession) found(profile Profile) (source, error) {
	result := source{version: session.version, authority: session.authority(profile)}
	if session.data == nil {
		return result, nil
	}
	value, err := session.field(profile.Field)
	result.value = value
	return result, err
}

func (session *baoSession) field(name string) (string, error) {
	value, ok := session.data[name].(string)
	if !ok {
		return "", errors.New("the secret has no text field with the configured name")
	}
	return value, nil
}

func (session *baoSession) authority(profile Profile) map[string]any {
	authority := map[string]any{"authMethod": profile.Auth.Method, "engine": profile.Engine,
		"address": profile.Address, "namespace": profile.Namespace, "entityId": session.entityID,
		"policies": session.policies, "mount": profile.Mount, "path": profile.Path,
		"field": profile.Field}
	if profile.Auth.Method == authJWT {
		authority["authMount"], authority["role"] = profile.Auth.Mount, profile.Auth.Role
	}
	return authority
}

// call performs one operation. Errors never contain a response body, because
// it could repeat a credential.
func (session *baoSession) call(ctx context.Context, method, path string, request, response any) error {
	var body []byte
	if request != nil {
		encoded, err := json.Marshal(request)
		if err != nil {
			return errors.New("the request cannot be encoded")
		}
		body = encoded
	}
	var last error
	for attempt := range baoAttempts {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return errors.New("the request was cancelled")
			case <-time.After(time.Duration(attempt) * 250 * time.Millisecond):
			}
		}
		retry, err := session.attempt(ctx, method, path, body, response)
		if err == nil {
			return nil
		}
		last = err
		if !retry || ctx.Err() != nil {
			return err
		}
	}
	return last
}

func (session *baoSession) attempt(ctx context.Context, method, path string, body []byte,
	response any,
) (bool, error) {
	limited, cancel := context.WithTimeout(ctx, baoRequestTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(limited, method,
		session.profile.Address+"/v1/"+path, bytes.NewReader(body))
	if err != nil {
		return false, errors.New("the request cannot be built")
	}
	if session.token != "" {
		request.Header.Set("X-Vault-Token", session.token)
	}
	if session.profile.Namespace != "" {
		request.Header.Set("X-Vault-Namespace", session.profile.Namespace)
	}
	if len(body) > 0 {
		request.Header.Set("Content-Type", "application/json")
	}
	answer, err := session.http.Do(request)
	if err != nil {
		var certificate *tls.CertificateVerificationError
		if errors.As(err, &certificate) {
			return false, errors.New("the server certificate is not trusted")
		}
		return true, errors.New("the server did not answer")
	}
	contents, readErr := io.ReadAll(io.LimitReader(answer.Body, maximumResponse+1))
	_ = answer.Body.Close()
	defer clear(contents)
	switch {
	case answer.StatusCode >= 500:
		return true, fmt.Errorf("the server answered with status %d", answer.StatusCode)
	case answer.StatusCode < 200 || answer.StatusCode > 299:
		return false, fmt.Errorf("the server answered with status %d", answer.StatusCode)
	case readErr != nil:
		return true, errors.New("the answer was incomplete")
	case len(contents) > maximumResponse:
		return false, errors.New("the answer is too large")
	case response == nil:
		return false, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(contents))
	decoder.UseNumber()
	if decoder.Decode(response) != nil {
		return false, errors.New("the answer is not valid")
	}
	return false, nil
}
