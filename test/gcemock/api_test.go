package gcemock_test

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/projectious-work/ainfra/test/gcemock"
)

const (
	network    = `{"name":"net"}`
	subnetwork = `{"name":"sub","ipCidrRange":"10.0.0.0/24","network":"projects/p/global/networks/net"}`
	instance   = `{"name":"vm","disks":[{"autoDelete":true,"initializeParams":{"sourceImage":"projects/debian-cloud/global/images/family/debian-13"}}],
		"networkInterfaces":[{"subnetwork":"projects/p/regions/r/subnetworks/sub"}]}`
)

type client struct {
	t           *testing.T
	base, token string
}

func start(t *testing.T) (*gcemock.API, client) {
	t.Helper()
	api := gcemock.New("p")
	server := httptest.NewServer(api)
	t.Cleanup(server.Close)
	c := client{t: t, base: server.URL}
	_, body := c.send("POST", gcemock.TokenPath, url.Values{"assertion": {"signed"}}.Encode())
	c.token, _ = body["access_token"].(string)
	return api, c
}

func (c client) send(method, path, body string) (int, map[string]any) {
	c.t.Helper()
	request, err := http.NewRequestWithContext(context.Background(), method, c.base+path, strings.NewReader(body))
	if err != nil {
		c.t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+c.token)
	if path == gcemock.TokenPath {
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		c.t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	var decoded map[string]any
	if err := json.NewDecoder(response.Body).Decode(&decoded); err != nil {
		c.t.Fatal(err)
	}
	return response.StatusCode, decoded
}

func (c client) expect(status int, method, path, body string) map[string]any {
	c.t.Helper()
	actual, decoded := c.send(method, "/compute/v1/projects/"+path, body)
	if actual != status {
		c.t.Fatalf("%s %s = %d %v, want %d", method, path, actual, decoded, status)
	}
	return decoded
}

func TestResourcesInUseCannotBeDeleted(t *testing.T) {
	t.Parallel()
	api, c := start(t)
	c.expect(404, "POST", "p/regions/r/subnetworks", subnetwork)
	c.expect(200, "POST", "p/global/networks", network)
	c.expect(409, "POST", "p/global/networks", network)
	c.expect(200, "POST", "p/regions/r/subnetworks", subnetwork)
	c.expect(200, "POST", "p/zones/r-a/instances", instance)
	if address := api.Get("instances", "vm")["networkInterfaces"].([]any)[0].(map[string]any)["networkIP"]; address != "10.0.0.2" {
		t.Errorf("address = %v", address)
	}
	want := map[string]int{"networks": 1, "subnetworks": 1, "instances": 1, "disks": 1}
	if got := api.Resources(); !maps.Equal(got, want) {
		t.Errorf("resources = %v", got)
	}

	c.expect(400, "DELETE", "p/global/networks/net", "")
	c.expect(400, "DELETE", "p/regions/r/subnetworks/sub", "")
	c.expect(200, "DELETE", "p/zones/r-a/instances/vm", "")
	c.expect(200, "DELETE", "p/regions/r/subnetworks/sub", "")
	c.expect(200, "DELETE", "p/global/networks/net", "")
	if got := api.Resources(); len(got) != 0 {
		t.Errorf("left behind: %v", got)
	}
}

func TestUnknownCallsAndForeignAccessAreRefused(t *testing.T) {
	t.Parallel()
	_, c := start(t)
	c.expect(501, "POST", "p/global/backendServices", `{"name":"x"}`)
	c.expect(501, "POST", "p/zones/r-a/instances/vm/stop", "")
	c.expect(403, "GET", "other/global/networks/net", "")
	c.expect(404, "GET", "debian-cloud/global/images/family/debian-99", "")
	c.token = "invented"
	c.expect(401, "GET", "p/global/networks/net", "")
}

func TestFailedOperationCreatesNothing(t *testing.T) {
	t.Parallel()
	api, c := start(t)
	api.Inject(gcemock.Fault{Method: "POST", Path: "global/networks", Code: "QUOTA_EXCEEDED"})
	operation := c.expect(200, "POST", "p/global/networks", network)
	if operation["error"] == nil {
		t.Errorf("operation succeeded: %v", operation)
	}
	c.expect(404, "GET", "p/global/networks/net", "")
	c.expect(200, "POST", "p/global/networks", network)
}
