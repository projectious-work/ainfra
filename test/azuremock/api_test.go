package azuremock_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/projectious-work/ainfra/test/azuremock"
)

const (
	group   = "/subscriptions/sub/resourceGroups/test"
	network = group + "/providers/Microsoft.Network/virtualNetworks/net"
	subnet  = network + "/subnets/nodes"
	nic     = group + "/providers/Microsoft.Network/networkInterfaces/nic"
	machine = group + "/providers/Microsoft.Compute/virtualMachines/vm"
)

type client struct {
	api   *azuremock.API
	token string
}

func newClient(t *testing.T) *client {
	t.Helper()
	api := azuremock.NewServer(azuremock.Options{
		SubscriptionID: "sub", TenantID: "tenant", ClientID: "client", ClientSecret: "secret",
	})
	t.Cleanup(api.Close)
	response, err := api.Client().PostForm("https://"+api.Host()+"/tenant/oauth2/v2.0/token",
		url.Values{"client_id": {"client"}, "client_secret": {"secret"}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	var issued struct {
		Token string `json:"access_token"`
	}
	if err := json.NewDecoder(response.Body).Decode(&issued); err != nil || issued.Token == "" {
		t.Fatalf("no token: %v", err)
	}
	return &client{api: api, token: issued.Token}
}

// call sends a request and requires the status.
func (c *client) call(t *testing.T, method, path, body string, want int) string {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), method,
		"https://"+c.api.Host()+path+"?api-version=test", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+c.token)
	response, err := c.api.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	contents, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != want {
		t.Fatalf("%s %s = %d, want %d: %s", method, path, response.StatusCode, want, contents)
	}
	return string(contents)
}

func (c *client) createMachine(t *testing.T) {
	t.Helper()
	c.call(t, "PUT", group, `{"location":"test"}`, 200)
	c.call(t, "PUT", network, `{"properties":{}}`, 201)
	c.call(t, "PUT", subnet, `{"properties":{"addressPrefix":"10.0.0.0/29"}}`, 201)
	c.call(t, "PUT", nic, interfaceIn(subnet), 201)
	c.call(t, "PUT", machine, `{"properties":{"osProfile":{"customData":"private"},
		"networkProfile":{"networkInterfaces":[{"id":"`+nic+`"}]}}}`, 201)
}

func interfaceIn(subnet string) string {
	return `{"properties":{"ipConfigurations":[{"name":"a","properties":{"subnet":{"id":"` + subnet + `"}}}]}}`
}

func TestAccessNeedsTheRightSecretAndToken(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	response, err := c.api.Client().PostForm("https://"+c.api.Host()+"/tenant/oauth2/v2.0/token",
		url.Values{"client_id": {"client"}, "client_secret": {"wrong"}})
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Errorf("a wrong secret gives %d", response.StatusCode)
	}
	c.token = "wrong"
	c.call(t, "GET", group, "", 401)
}

func TestMachineLifecycle(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	c.createMachine(t)
	if shown := c.call(t, "GET", nic, "", 200); !strings.Contains(shown, `"10.0.0.4"`) {
		t.Errorf("the first four addresses are reserved: %s", shown)
	}
	if shown := c.call(t, "GET", machine, "", 200); strings.Contains(shown, "customData") {
		t.Errorf("custom data is shown: %s", shown)
	}
	c.call(t, "DELETE", nic, "", 400)
	c.call(t, "DELETE", machine, "", 202)
	c.call(t, "DELETE", nic, "", 202)
	if got := c.api.Resources()["Microsoft.Compute/disks"]; got != 1 {
		t.Errorf("%d disks are left, want 1, because Azure keeps the disk", got)
	}
	c.call(t, "DELETE", group, "", 202)
	if got := c.api.Resources(); len(got) != 0 {
		t.Errorf("the group left %v", got)
	}
}

func TestInvalidRequestsAreRefused(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	c.call(t, "PUT", network, `{"properties":{}}`, 404)
	c.createMachine(t)
	c.call(t, "PUT", nic+"2", interfaceIn(subnet+"-missing"), 400)
	c.call(t, "PUT", nic+"2", `{`, 400)
	c.call(t, "GET", group+"/providers/Microsoft.Sql/servers/a", "", 501)
	// The subnet has eight addresses, of which Azure keeps five.
	c.call(t, "PUT", nic+"2", interfaceIn(subnet), 201)
	c.call(t, "PUT", nic+"3", interfaceIn(subnet), 201)
	c.call(t, "PUT", nic+"4", interfaceIn(subnet), 400)
}

func TestFaultsApplyOnlyAsOftenAsRequested(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	c.api.Inject(azuremock.Fault{Method: "PUT", Path: "/resourcegroups/", Skip: 1, Times: 1, Status: 429, Code: "TooManyRequests"})
	c.call(t, "PUT", group, `{}`, 200)
	c.call(t, "PUT", group, `{}`, 429)
	c.call(t, "PUT", group, `{}`, 200)
}

func TestLateFaultLeavesAFailedResource(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	c.call(t, "PUT", group, `{}`, 200)
	c.api.Inject(azuremock.Fault{Late: true, Method: "PUT", Path: "/virtualNetworks/", Times: 1, Code: "AllocationFailed"})
	c.call(t, "PUT", network, `{"properties":{}}`, 201)
	if shown := c.call(t, "GET", network, "", 200); !strings.Contains(shown, `"provisioningState":"Failed"`) {
		t.Errorf("the resource does not show the failure: %s", shown)
	}
	c.call(t, "GET", "/operations/000001", "", 200)
	if shown := c.call(t, "GET", "/operations/000001", "", 200); !strings.Contains(shown, "AllocationFailed") {
		t.Errorf("the operation does not show the failure: %s", shown)
	}
	c.call(t, "PUT", network, `{"properties":{}}`, 200)
	if shown := c.call(t, "GET", network, "", 200); !strings.Contains(shown, `"provisioningState":"Succeeded"`) {
		t.Errorf("the repeated change is not shown: %s", shown)
	}
}
