package hcloudmock_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/projectious-work/ainfra/test/hcloudmock"
)

const publicKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAABAgMEBQYHCAkKCwwNDg8QERITFBUWFxgZGhscHR4f mock"

type client struct {
	t    *testing.T
	base string
}

type document map[string]any

func start(t *testing.T, options hcloudmock.Options) (*hcloudmock.API, client) {
	t.Helper()
	api := hcloudmock.New(options)
	server := httptest.NewServer(api)
	t.Cleanup(server.Close)
	return api, client{t, server.URL}
}

func (c client) send(token, method, path string, body any) (int, document, error) {
	c.t.Helper()
	contents, err := json.Marshal(body)
	if err != nil {
		c.t.Fatal(err)
	}
	request, err := http.NewRequestWithContext(context.Background(), method, c.base+path, bytes.NewReader(contents))
	if err != nil {
		c.t.Fatal(err)
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = response.Body.Close() }()
	var decoded document
	if response.StatusCode != http.StatusNoContent {
		if err := json.NewDecoder(response.Body).Decode(&decoded); err != nil {
			c.t.Fatalf("%s %s: decode response: %v", method, path, err)
		}
	}
	return response.StatusCode, decoded, nil
}

// expect sends a call and fails the test unless it answers with status.
func (c client) expect(status int, method, path string, body any) document {
	c.t.Helper()
	actual, decoded, err := c.send("token", method, path, body)
	if err != nil {
		c.t.Fatal(err)
	}
	if actual != status {
		c.t.Fatalf("%s %s = %d %v, want %d", method, path, actual, decoded, status)
	}
	return decoded
}

func (c client) refused(status int, code, method, path string, body any) {
	c.t.Helper()
	if actual := c.expect(status, method, path, body).at("error", "code"); actual != code {
		c.t.Fatalf("%s %s code = %v, want %s", method, path, actual, code)
	}
}

func (d document) at(path ...string) any {
	var current any = map[string]any(d)
	for _, key := range path {
		object, ok := current.(map[string]any)
		if !ok {
			return nil
		}
		current = object[key]
	}
	return current
}

func (d document) id(resource string) int64 {
	number, _ := d.at(resource, "id").(float64)
	return int64(number)
}

func (c client) network(name string) int64 {
	c.t.Helper()
	return c.expect(201, "POST", "/v1/networks", document{
		"name": name, "ip_range": "10.42.0.0/16",
		"subnets": []document{{"type": "cloud", "network_zone": "eu-central", "ip_range": "10.42.0.0/24"}},
	}).id("network")
}

func (c client) server(name string, extra document) document {
	c.t.Helper()
	body := document{"name": name, "server_type": "cx23", "image": "debian-13", "location": "nbg1"}
	for key, value := range extra {
		body[key] = value
	}
	return c.expect(201, "POST", "/v1/servers", body)
}

func TestAuthentication(t *testing.T) {
	t.Parallel()
	_, c := start(t, hcloudmock.Options{Token: "right"})
	for token, want := range map[string]int{"": 401, "wrong": 401, "right": 200} {
		status, _, err := c.send(token, "GET", "/v1/servers", nil)
		if err != nil || status != want {
			t.Errorf("token %q = %d, %v, want %d", token, status, err, want)
		}
	}
}

func TestUnsimulatedEndpointIsExplicit(t *testing.T) {
	t.Parallel()
	_, c := start(t, hcloudmock.Options{})
	c.refused(501, "mock_unsupported", "GET", "/v1/load_balancers", nil)
}

func TestActionFinishesAfterConfiguredPolls(t *testing.T) {
	t.Parallel()
	_, c := start(t, hcloudmock.Options{ActionPolls: 2})
	created := c.server("node", nil)
	if status := created.at("action", "status"); status != "running" {
		t.Fatalf("created action = %v", status)
	}
	path := fmt.Sprintf("/v1/actions/%d", created.id("action"))
	for poll, want := range []string{"running", "running", "success", "success"} {
		if status := c.expect(200, "GET", path, nil).at("action", "status"); status != want {
			t.Errorf("poll %d = %v, want %s", poll, status, want)
		}
	}
	listed, _ := c.expect(200, "GET", fmt.Sprintf("/v1/actions?id=%d", created.id("action")), nil)["actions"].([]any)
	if len(listed) != 1 {
		t.Errorf("listed actions = %v", listed)
	}
}

func TestListingFiltersAndPaginates(t *testing.T) {
	t.Parallel()
	_, c := start(t, hcloudmock.Options{})
	for index := range 60 {
		c.expect(201, "POST", "/v1/placement_groups", document{
			"name": fmt.Sprintf("group-%02d", index), "type": "spread",
			"labels": document{"even": fmt.Sprint(index%2 == 0), "owner": "ainfra"},
		})
	}
	for query, want := range map[string]int{
		"":                    25,
		"?per_page=50":        50,
		"?per_page=50&page=2": 10,
		"?per_page=500":       50,
		"?page=9":             0,
		"?name=group-07":      1,
		"?per_page=50&label_selector=even%3D%3Dtrue":         30,
		"?per_page=50&label_selector=even%21%3Dtrue%2Cowner": 30,
		"?label_selector=%21owner":                           0,
		"?label_selector=owner%3Dainfra%2Cmissing":           0,
	} {
		response := c.expect(200, "GET", "/v1/placement_groups"+query, nil)
		if items, _ := response["placement_groups"].([]any); len(items) != want {
			t.Errorf("%q returned %d items, want %d", query, len(items), want)
		}
	}
	meta := c.expect(200, "GET", "/v1/placement_groups?per_page=50", nil)
	if meta.at("meta", "pagination", "next_page") != 2.0 || meta.at("meta", "pagination", "total_entries") != 60.0 {
		t.Errorf("pagination = %v", meta.at("meta", "pagination"))
	}
	c.refused(422, "invalid_input", "GET", "/v1/placement_groups?label_selector=a+in+(b)", nil)
}

func TestInvalidRequestsAreRefused(t *testing.T) {
	t.Parallel()
	_, c := start(t, hcloudmock.Options{})
	c.network("taken")
	server := func(change document) document {
		body := document{"name": "node", "server_type": "cx23", "image": "debian-13"}
		for key, value := range change {
			body[key] = value
		}
		return body
	}
	for name, test := range map[string]struct {
		status     int
		code, path string
		body       any
	}{
		"malformed body":     {400, "json_error", "/v1/servers", "text"},
		"duplicate name":     {409, "uniqueness_error", "/v1/networks", document{"name": "taken", "ip_range": "10.0.0.0/8"}},
		"public range":       {422, "invalid_input", "/v1/networks", document{"name": "n", "ip_range": "8.8.0.0/16"}},
		"host bits":          {422, "invalid_input", "/v1/networks", document{"name": "n", "ip_range": "10.0.0.1/16"}},
		"bad SSH key":        {422, "invalid_input", "/v1/ssh_keys", document{"name": "k", "public_key": "ssh-ed25519 REPLACE"}},
		"missing name":       {422, "invalid_input", "/v1/servers", server(document{"name": ""})},
		"unknown type":       {422, "invalid_input", "/v1/servers", server(document{"server_type": "cx1"})},
		"unknown image":      {422, "invalid_input", "/v1/servers", server(document{"image": "beos"})},
		"unknown location":   {422, "invalid_input", "/v1/servers", server(document{"location": "moon"})},
		"unknown SSH key":    {404, "not_found", "/v1/servers", server(document{"ssh_keys": []int{1}})},
		"unknown firewall":   {404, "not_found", "/v1/servers", server(document{"firewalls": []document{{"firewall": 1}}})},
		"port without need":  {422, "invalid_input", "/v1/firewalls", document{"name": "f", "rules": []document{{"direction": "in", "protocol": "icmp", "port": "1", "source_ips": []string{"10.0.0.0/8"}}}}},
		"rule without scope": {422, "invalid_input", "/v1/firewalls", document{"name": "f", "rules": []document{{"direction": "in", "protocol": "tcp", "port": "22"}}}},
	} {
		t.Run(name, func(t *testing.T) {
			client{t, c.base}.refused(test.status, test.code, "POST", test.path, test.body)
		})
	}
}

func TestServerNetworkAttachment(t *testing.T) {
	t.Parallel()
	_, c := start(t, hcloudmock.Options{})
	network := c.network("private")
	first := c.server("one", document{"networks": []int64{network}})
	second := c.server("two", nil)
	attach := fmt.Sprintf("/v1/servers/%d/actions/attach_to_network", second.id("server"))
	c.refused(409, "ip_not_available", "POST", attach, document{"network": network, "ip": "10.42.0.2"})
	c.refused(409, "ip_not_available", "POST", attach, document{"network": network, "ip": "10.42.9.9"})
	c.expect(201, "POST", attach, document{"network": network})
	c.refused(409, "server_already_attached", "POST", attach, document{"network": network})

	for id, want := range map[int64]string{first.id("server"): "10.42.0.2", second.id("server"): "10.42.0.3"} {
		attached, _ := c.expect(200, "GET", fmt.Sprintf("/v1/servers/%d", id), nil).at("server", "private_net").([]any)
		if len(attached) != 1 || document(attached[0].(map[string]any))["ip"] != want {
			t.Errorf("server %d private_net = %v, want %s", id, attached, want)
		}
	}
	path := fmt.Sprintf("/v1/networks/%d", network)
	c.refused(409, "resource_in_use", "POST", path+"/actions/delete_subnet", document{"ip_range": "10.42.0.0/24"})
	c.expect(204, "DELETE", path, nil)
	if attached, _ := c.expect(200, "GET", fmt.Sprintf("/v1/servers/%d", first.id("server")), nil).at("server", "private_net").([]any); len(attached) != 0 {
		t.Errorf("deleted network is still attached: %v", attached)
	}
}

func TestReferencesBlockOrFollowDeletion(t *testing.T) {
	t.Parallel()
	api, c := start(t, hcloudmock.Options{})
	key := c.expect(201, "POST", "/v1/ssh_keys", document{"name": "k", "public_key": publicKey}).id("ssh_key")
	wall := c.expect(201, "POST", "/v1/firewalls", document{"name": "f"}).id("firewall")
	group := c.expect(201, "POST", "/v1/placement_groups", document{"name": "g", "type": "spread"}).id("placement_group")
	server := c.server("node", document{
		"ssh_keys": []int64{key}, "firewalls": []document{{"firewall": wall}}, "placement_group": group,
	}).id("server")

	members, _ := c.expect(200, "GET", fmt.Sprintf("/v1/placement_groups/%d", group), nil).at("placement_group", "servers").([]any)
	if len(members) != 1 {
		t.Errorf("placement group members = %v", members)
	}
	serverPath := fmt.Sprintf("/v1/servers/%d", server)
	c.refused(409, "resource_in_use", "DELETE", fmt.Sprintf("/v1/firewalls/%d", wall), nil)
	c.expect(201, "POST", serverPath+"/actions/change_protection", document{"delete": true})
	c.refused(423, "protected", "DELETE", serverPath, nil)
	c.expect(201, "POST", serverPath+"/actions/change_protection", document{"delete": false})
	c.refused(422, "server_not_stopped", "POST", serverPath+"/actions/change_type", document{"server_type": "cx33"})
	c.expect(201, "POST", serverPath+"/actions/poweroff", nil)
	c.expect(201, "POST", serverPath+"/actions/change_type", document{"server_type": "cx33"})

	c.expect(200, "DELETE", serverPath, nil)
	c.expect(204, "DELETE", fmt.Sprintf("/v1/firewalls/%d", wall), nil)
	c.expect(204, "DELETE", fmt.Sprintf("/v1/placement_groups/%d", group), nil)
	if left := api.Resources(); len(left) != 1 || left["ssh_keys"] != 1 {
		t.Errorf("resources = %v, want only the SSH key", left)
	}
}

func TestFaults(t *testing.T) {
	t.Parallel()
	group := func(name string) document { return document{"name": name, "type": "spread"} }

	t.Run("error applies after skip and only as often as asked", func(t *testing.T) {
		t.Parallel()
		_, c := start(t, hcloudmock.Options{})
		c.expect(204, "POST", "/_mock/faults", hcloudmock.Fault{
			Mode: hcloudmock.FaultError, Method: "POST", Path: "/v1/placement_groups",
			Skip: 1, Times: 2, Status: 429, Code: "rate_limit_exceeded",
		})
		c.expect(201, "POST", "/v1/placement_groups", group("a"))
		c.refused(429, "rate_limit_exceeded", "POST", "/v1/placement_groups", group("b"))
		c.refused(429, "rate_limit_exceeded", "POST", "/v1/placement_groups", group("b"))
		c.expect(201, "POST", "/v1/placement_groups", group("b"))
	})
	t.Run("dropped request changes nothing, dropped response does", func(t *testing.T) {
		t.Parallel()
		for mode, want := range map[hcloudmock.FaultMode]int{hcloudmock.FaultDropRequest: 0, hcloudmock.FaultDropResponse: 1} {
			api, c := start(t, hcloudmock.Options{})
			if err := api.Inject(hcloudmock.Fault{Mode: mode, Path: "/v1/placement_groups"}); err != nil {
				t.Fatal(err)
			}
			if _, _, err := c.send("token", "POST", "/v1/placement_groups", group("a")); err == nil {
				t.Errorf("%s: call succeeded", mode)
			}
			if got := api.Resources()["placement_groups"]; got != want {
				t.Errorf("%s: %d groups exist, want %d", mode, got, want)
			}
		}
	})
	t.Run("failed action", func(t *testing.T) {
		t.Parallel()
		api, c := start(t, hcloudmock.Options{})
		if err := api.Inject(hcloudmock.Fault{Mode: hcloudmock.FaultFailAction, Path: "/v1/servers"}); err != nil {
			t.Fatal(err)
		}
		if created := c.server("node", nil); created.at("action", "status") != "error" {
			t.Errorf("action = %v", created["action"])
		}
	})
	t.Run("invalid faults are refused", func(t *testing.T) {
		t.Parallel()
		_, c := start(t, hcloudmock.Options{})
		for _, body := range []any{
			document{"mode": "explode", "path": "/v1/servers"},
			document{"mode": "drop-request"},
			document{"mode": "error", "path": "/v1/servers"},
			document{"mode": "drop-request", "path": "/v1/servers", "typo": 1},
		} {
			c.refused(422, "invalid_input", "POST", "/_mock/faults", body)
		}
	})
}

func TestControlReportsAndResets(t *testing.T) {
	t.Parallel()
	api, c := start(t, hcloudmock.Options{})
	c.network("private")
	if got := c.expect(200, "GET", "/_mock/resources", nil); got["networks"] != 1.0 {
		t.Errorf("resources = %v", got)
	}
	want := hcloudmock.Request{Method: "POST", Path: "/v1/networks", Status: 201}
	if got := api.Requests(); len(got) != 1 || got[0] != want {
		t.Errorf("requests = %v", got)
	}
	c.expect(204, "POST", "/_mock/reset", nil)
	if left, requests := api.Resources(), api.Requests(); len(left) != 0 || len(requests) != 0 {
		t.Errorf("after reset: %v, %v", left, requests)
	}
}
