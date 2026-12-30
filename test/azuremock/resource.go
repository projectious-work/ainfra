package azuremock

import (
	"fmt"
	"maps"
	"net/http"
	"net/netip"
	"slices"
	"strings"
)

// The simulated resource types.
const (
	resourceGroups  = "resourceGroups"
	virtualNetworks = "Microsoft.Network/virtualNetworks"
	subnets         = "Microsoft.Network/virtualNetworks/subnets"
	publicAddresses = "Microsoft.Network/publicIPAddresses"
	natGateways     = "Microsoft.Network/natGateways"
	interfaces      = "Microsoft.Network/networkInterfaces"
	securityGroups  = "Microsoft.Network/networkSecurityGroups"
	virtualMachines = "Microsoft.Compute/virtualMachines"
	disks           = "Microsoft.Compute/disks"
)

var kinds = []string{
	resourceGroups, virtualNetworks, subnets, publicAddresses, natGateways,
	interfaces, securityGroups, virtualMachines, disks,
}

// reservedAddresses is the number of addresses that Azure keeps at the start
// of every subnet.
const reservedAddresses = 4

type resource struct {
	id, name, kind string
	body           map[string]any
}

func (r *resource) properties() map[string]any { return object(r.body, "properties") }

// object returns the named member, which it creates when it is missing.
func object(parent map[string]any, name string) map[string]any {
	child, ok := parent[name].(map[string]any)
	if !ok {
		child = map[string]any{}
		parent[name] = child
	}
	return child
}

// key makes resource IDs comparable. Azure ignores their case.
func key(id string) string { return strings.ToLower(id) }

// parse returns name and type of a resource ID in this subscription. Parts of
// a resource, such as an IP configuration, have no type of their own here.
func (a *API) parse(id string) (name, kind string, ok bool) {
	parts := strings.Split(strings.Trim(id, "/"), "/")
	if len(parts) < 4 || len(parts)%2 != 0 || !strings.EqualFold(parts[0], "subscriptions") ||
		!strings.EqualFold(parts[1], a.options.SubscriptionID) || !strings.EqualFold(parts[2], resourceGroups) {
		return "", "", false
	}
	candidate := parts[2]
	if len(parts) > 4 {
		if len(parts) < 8 || !strings.EqualFold(parts[4], "providers") {
			return "", "", false
		}
		candidate = parts[5]
		for index := 6; index < len(parts); index += 2 {
			candidate += "/" + parts[index]
		}
	}
	for _, kind := range kinds {
		if strings.EqualFold(kind, candidate) {
			return parts[len(parts)-1], kind, true
		}
	}
	return "", "", false
}

func groupOf(id string) string { return strings.Join(strings.Split(id, "/")[:5], "/") }

func (a *API) serveResource(header http.Header, r *http.Request) (int, any, error) {
	if group, found := strings.CutSuffix(r.URL.Path, "/resources"); found && r.Method == http.MethodGet {
		return a.listGroup(group)
	}
	name, kind, ok := a.parse(r.URL.Path)
	if !ok {
		return 0, nil, refuse(http.StatusNotImplemented, "MockUnsupported",
			"the mock does not simulate %s %s", r.Method, r.URL.Path)
	}
	existing := a.resources[key(r.URL.Path)]
	switch r.Method {
	case http.MethodPut:
		return a.put(header, r, existing, name, kind)
	case http.MethodGet:
		if existing == nil {
			return 0, nil, notFound(r.URL.Path)
		}
		return http.StatusOK, a.view(existing), nil
	case http.MethodDelete:
		if existing == nil {
			return http.StatusNoContent, nil, nil
		}
		if err := a.remove(existing); err != nil {
			return 0, nil, err
		}
		a.startOperation(header)
		return http.StatusAccepted, nil, nil
	}
	return 0, nil, refuse(http.StatusNotImplemented, "MockUnsupported",
		"the mock does not simulate %s %s", r.Method, r.URL.Path)
}

func notFound(id string) error {
	return refuse(http.StatusNotFound, "ResourceNotFound", "the resource '%s' was not found", id)
}

func (a *API) listGroup(group string) (int, any, error) {
	if a.resources[key(group)] == nil {
		return 0, nil, notFound(group)
	}
	list := []any{}
	for _, member := range a.sorted() {
		// Like Azure, the list has no parts of other resources.
		if member.kind != resourceGroups && member.kind != subnets && key(groupOf(member.id)) == key(group) {
			list = append(list, map[string]any{"id": member.id, "name": member.name, "type": member.kind})
		}
	}
	return http.StatusOK, map[string]any{"value": list}, nil
}

func (a *API) sorted() []*resource {
	all := make([]*resource, 0, len(a.resources))
	for _, existing := range a.resources {
		all = append(all, existing)
	}
	slices.SortFunc(all, func(x, y *resource) int { return strings.Compare(x.id, y.id) })
	return all
}

func (a *API) put(header http.Header, r *http.Request, existing *resource, name, kind string) (int, any, error) {
	body, err := decode(r)
	if err != nil {
		return 0, nil, err
	}
	updated := &resource{id: r.URL.Path, name: name, kind: kind, body: body}
	if kind != resourceGroups && a.resources[key(groupOf(updated.id))] == nil {
		return 0, nil, refuse(http.StatusNotFound, "ResourceGroupNotFound", "the group of '%s' was not found", updated.id)
	}
	for _, reference := range a.references(updated) {
		if a.resources[key(reference)] == nil {
			return 0, nil, refuse(http.StatusBadRequest, "InvalidResourceReference",
				"'%s' refers to '%s', which does not exist", updated.id, reference)
		}
	}
	if err := a.complete(updated, existing); err != nil {
		return 0, nil, err
	}
	body["id"], body["name"], body["type"] = updated.id, name, kind
	updated.properties()["provisioningState"] = "Succeeded"
	a.resources[key(updated.id)] = updated
	if kind == resourceGroups {
		return http.StatusOK, a.view(updated), nil
	}
	a.startOperation(header)
	if existing == nil {
		return http.StatusCreated, a.view(updated), nil
	}
	return http.StatusOK, a.view(updated), nil
}

// complete checks what Azure checks and adds what Azure decides.
func (a *API) complete(updated, existing *resource) error {
	properties := updated.properties()
	switch updated.kind {
	case virtualNetworks:
		delete(properties, "subnets")
	case subnets:
		network := updated.id[:strings.LastIndex(strings.ToLower(updated.id), "/subnets/")]
		if a.resources[key(network)] == nil {
			return notFound(network)
		}
	case publicAddresses:
		if existing != nil {
			properties["ipAddress"] = existing.properties()["ipAddress"]
			return nil
		}
		a.sequence++
		properties["ipAddress"] = fmt.Sprintf("203.0.113.%d", a.sequence%250+1)
	case natGateways:
		return a.requireMatchingSKU(updated)
	case interfaces:
		return a.assignAddresses(updated, existing)
	case virtualMachines:
		// Azure never returns the custom data of a machine.
		delete(object(properties, "osProfile"), "customData")
		// It leaves out optional capabilities that are all off.
		capabilities := object(properties, "additionalCapabilities")
		if capabilities["hibernationEnabled"] != true && capabilities["ultraSSDEnabled"] != true {
			delete(properties, "additionalCapabilities")
		}
		a.createDisk(updated)
	}
	return nil
}

// requireMatchingSKU refuses a NAT gateway with an address of another SKU.
func (a *API) requireMatchingSKU(gateway *resource) error {
	for _, reference := range a.references(gateway) {
		address := a.resources[key(reference)]
		if address.kind == publicAddresses &&
			object(address.body, "sku")["name"] != object(gateway.body, "sku")["name"] {
			return refuse(http.StatusBadRequest, "NatGatewayAndPublicIpSkuMismatch",
				"'%s' and '%s' have different SKUs", gateway.id, address.id)
		}
	}
	return nil
}

func configurations(networkInterface *resource) []map[string]any {
	var found []map[string]any
	list, _ := networkInterface.properties()["ipConfigurations"].([]any)
	for _, entry := range list {
		if configuration, ok := entry.(map[string]any); ok {
			found = append(found, object(configuration, "properties"))
		}
	}
	return found
}

// assignAddresses gives each configuration the next free address of its
// subnet. An interface keeps its address when it is updated.
func (a *API) assignAddresses(updated, existing *resource) error {
	for index, configuration := range configurations(updated) {
		if existing != nil {
			if previous := configurations(existing); index < len(previous) {
				configuration["privateIPAddress"] = previous[index]["privateIPAddress"]
				continue
			}
		}
		reference, _ := object(configuration, "subnet")["id"].(string)
		subnet := a.resources[key(reference)]
		if subnet == nil {
			return refuse(http.StatusBadRequest, "SubnetRequired", "'%s' has no subnet", updated.id)
		}
		address, err := a.freeAddress(subnet)
		if err != nil {
			return err
		}
		configuration["privateIPAddress"] = address
	}
	return nil
}

func (a *API) freeAddress(subnet *resource) (string, error) {
	text, _ := subnet.properties()["addressPrefix"].(string)
	if list, _ := subnet.properties()["addressPrefixes"].([]any); text == "" && len(list) > 0 {
		text, _ = list[0].(string)
	}
	prefix, err := netip.ParsePrefix(text)
	if err != nil {
		return "", refuse(http.StatusBadRequest, "InvalidAddressPrefix", "'%s' has no valid prefix", subnet.id)
	}
	used := map[string]bool{}
	for _, other := range a.resources {
		if other.kind == interfaces {
			for _, configuration := range configurations(other) {
				address, _ := configuration["privateIPAddress"].(string)
				used[address] = true
			}
		}
	}
	address := prefix.Masked().Addr()
	for range reservedAddresses {
		address = address.Next()
	}
	for ; prefix.Contains(address.Next()); address = address.Next() {
		if !used[address.String()] {
			return address.String(), nil
		}
	}
	return "", refuse(http.StatusBadRequest, "SubnetIsFull", "'%s' has no free address", subnet.id)
}

// createDisk adds the system disk that Azure creates with a machine.
func (a *API) createDisk(machine *resource) {
	system := object(object(machine.properties(), "storageProfile"), "osDisk")
	name, _ := system["name"].(string)
	if name == "" {
		name = machine.name + "_OsDisk"
		system["name"] = name
	}
	id := groupOf(machine.id) + "/providers/" + disks + "/" + name
	object(system, "managedDisk")["id"] = id
	if system["diskSizeGB"] == nil {
		system["diskSizeGB"] = 30
	}
	if a.resources[key(id)] == nil {
		a.resources[key(id)] = &resource{id: id, name: name, kind: disks, body: map[string]any{
			"id": id, "name": name, "type": disks, "location": machine.body["location"],
			"properties": map[string]any{"provisioningState": "Succeeded", "diskSizeGB": system["diskSizeGB"]},
		}}
	}
	machine.properties()["vmId"] = fmt.Sprintf("00000000-0000-0000-0000-%012d", a.sequence)
}

// references returns the IDs of other simulated resources in a resource.
func (a *API) references(from *resource) []string {
	var found []string
	var visit func(any)
	visit = func(value any) {
		switch value := value.(type) {
		case []any:
			for _, entry := range value {
				visit(entry)
			}
		case map[string]any:
			for name, entry := range value {
				id, isText := entry.(string)
				if !isText || name != "id" {
					visit(entry)
					continue
				}
				if _, _, known := a.parse(id); known && !strings.HasPrefix(key(id), key(from.id)) {
					found = append(found, id)
				}
			}
		}
	}
	visit(from.body["properties"])
	return found
}

// remove deletes a resource unless another one uses it. A resource group takes
// its whole content with it.
func (a *API) remove(target *resource) error {
	if target.kind != resourceGroups {
		for _, other := range a.sorted() {
			for _, reference := range a.references(other) {
				if key(reference) == key(target.id) {
					return refuse(http.StatusBadRequest, "ResourceInUse", "'%s' is used by '%s'", target.id, other.id)
				}
			}
		}
	}
	delete(a.resources, key(target.id))
	for id := range a.resources {
		if strings.HasPrefix(id, key(target.id)+"/") {
			delete(a.resources, id)
		}
	}
	return nil
}

// view returns a resource as Azure shows it.
func (a *API) view(of *resource) any {
	if of.kind != virtualNetworks {
		return of.body
	}
	// A network shows its subnets, which are resources of their own.
	list := []any{}
	for _, other := range a.sorted() {
		if other.kind == subnets && strings.HasPrefix(key(other.id), key(of.id)+"/") {
			list = append(list, other.body)
		}
	}
	body, properties := maps.Clone(of.body), maps.Clone(of.properties())
	properties["subnets"], body["properties"] = list, properties
	return body
}
