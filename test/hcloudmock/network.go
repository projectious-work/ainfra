package hcloudmock

import (
	"net/http"
	"net/netip"
	"slices"
)

type network struct {
	identity
	IPRange               netip.Prefix    `json:"ip_range"`
	Subnets               []subnet        `json:"subnets"`
	Routes                []route         `json:"routes"`
	Protection            map[string]bool `json:"protection"`
	ExposeRoutesToVSwitch bool            `json:"expose_routes_to_vswitch"`
}

type subnet struct {
	Type        string       `json:"type"`
	IPRange     netip.Prefix `json:"ip_range"`
	NetworkZone string       `json:"network_zone"`
	Gateway     netip.Addr   `json:"gateway"`
}

type route struct {
	Destination netip.Prefix `json:"destination"`
	Gateway     netip.Addr   `json:"gateway"`
}

type networkView struct {
	network
	Servers       []int64 `json:"servers"`
	LoadBalancers []int64 `json:"load_balancers"`
}

func (a *API) networkView(target *network) any {
	return networkView{*target, a.serverIDs(func(s *server) bool { return s.attachment(target.ID) != nil }), []int64{}}
}

func (a *API) registerNetworks() {
	networks := collection[*network]{
		path: "networks", singular: "network",
		items: func() []*network { return a.project.networks },
		view:  a.networkView,
	}
	networks.register(a)
	a.handle("POST /v1/networks", a.createNetwork)
	a.handle("DELETE /v1/networks/{id}", func(c *call) (int, any, error) {
		target, err := networks.lookup(c)
		if err != nil {
			return 0, nil, err
		}
		if target.Protection["delete"] {
			return 0, nil, refuse(http.StatusLocked, "protected", "network deletion is protected")
		}
		// The API detaches servers from a network that is deleted.
		for _, attached := range a.project.servers {
			attached.detach(target.ID)
		}
		a.project.networks = remove(a.project.networks, target.ID)
		return http.StatusNoContent, nil, nil
	})
	operations := map[string]func(*call, *network) error{
		"add_subnet": addSubnet, "delete_subnet": a.deleteSubnet,
		"add_route": addRoute, "delete_route": deleteRoute,
		"change_ip_range": changeIPRange,
		"change_protection": func(c *call, target *network) error {
			return changeProtection(c, target.Protection)
		},
	}
	for name, operate := range operations {
		a.handle("POST /v1/networks/{id}/actions/"+name, func(c *call) (int, any, error) {
			target, err := networks.lookup(c)
			if err != nil {
				return 0, nil, err
			}
			if err := operate(c, target); err != nil {
				return 0, nil, err
			}
			started := a.startAction(c, name, actionResource{target.ID, "network"})
			return http.StatusCreated, map[string]any{"action": started}, nil
		})
	}
}

func (a *API) createNetwork(c *call) (int, any, error) {
	var body struct {
		Name                  string            `json:"name"`
		IPRange               netip.Prefix      `json:"ip_range"`
		Labels                map[string]string `json:"labels"`
		Subnets               []subnet          `json:"subnets"`
		Routes                []route           `json:"routes"`
		ExposeRoutesToVSwitch bool              `json:"expose_routes_to_vswitch"`
	}
	if err := decode(c, &body); err != nil {
		return 0, nil, err
	}
	if err := requireUniqueName(a.project.networks, body.Name, 0); err != nil {
		return 0, nil, err
	}
	if !validNetworkRange(body.IPRange) {
		return 0, nil, invalid("invalid input in field 'ip_range'")
	}
	created := &network{
		IPRange: body.IPRange, Subnets: []subnet{}, Routes: append([]route{}, body.Routes...),
		Protection: map[string]bool{"delete": false}, ExposeRoutesToVSwitch: body.ExposeRoutesToVSwitch,
	}
	for _, requested := range body.Subnets {
		if err := created.add(requested); err != nil {
			return 0, nil, err
		}
	}
	created.identity = a.newIdentity(body.Name, body.Labels)
	a.project.networks = append(a.project.networks, created)
	return http.StatusCreated, map[string]any{"network": a.networkView(created)}, nil
}

func validNetworkRange(prefix netip.Prefix) bool {
	return prefix.IsValid() && prefix.Addr().Is4() && prefix == prefix.Masked() &&
		prefix.Addr().IsPrivate() && prefix.Bits() <= 24
}

func contains(outer, inner netip.Prefix) bool {
	return inner.IsValid() && inner.Bits() >= outer.Bits() && outer.Contains(inner.Addr())
}

// add validates and appends a subnet.
func (n *network) add(requested subnet) error {
	if !contains(n.IPRange, requested.IPRange) || requested.IPRange != requested.IPRange.Masked() || requested.IPRange.Bits() > 30 {
		return invalid("subnet range %s is not a valid part of network range %s", requested.IPRange, n.IPRange)
	}
	if requested.Type != "cloud" && requested.Type != "server" {
		return invalid("the mock does not simulate subnet type %q", requested.Type)
	}
	if requested.NetworkZone != "eu-central" {
		return invalid("unknown network zone %q", requested.NetworkZone)
	}
	for _, existing := range n.Subnets {
		if existing.IPRange.Overlaps(requested.IPRange) {
			return invalid("subnet range %s overlaps %s", requested.IPRange, existing.IPRange)
		}
	}
	// The first address of the whole network is the gateway of every subnet.
	requested.Gateway = n.IPRange.Addr().Next()
	n.Subnets = append(n.Subnets, requested)
	return nil
}

func addSubnet(c *call, target *network) error {
	var body subnet
	if err := decode(c, &body); err != nil {
		return err
	}
	return target.add(body)
}

func (a *API) deleteSubnet(c *call, target *network) error {
	var body subnet
	if err := decode(c, &body); err != nil {
		return err
	}
	index := slices.IndexFunc(target.Subnets, func(s subnet) bool { return s.IPRange == body.IPRange })
	if index < 0 {
		return refuse(http.StatusNotFound, "not_found", "subnet %s not found", body.IPRange)
	}
	for _, candidate := range a.project.servers {
		if attached := candidate.attachment(target.ID); attached != nil && body.IPRange.Contains(attached.IP) {
			return refuse(http.StatusConflict, "resource_in_use", "subnet %s still has attached servers", body.IPRange)
		}
	}
	target.Subnets = slices.Delete(target.Subnets, index, index+1)
	return nil
}

func addRoute(c *call, target *network) error {
	var body route
	if err := decode(c, &body); err != nil {
		return err
	}
	if !body.Destination.IsValid() || !target.IPRange.Contains(body.Gateway) || slices.Contains(target.Routes, body) {
		return invalid("invalid or duplicate route")
	}
	target.Routes = append(target.Routes, body)
	return nil
}

func deleteRoute(c *call, target *network) error {
	var body route
	if err := decode(c, &body); err != nil {
		return err
	}
	index := slices.Index(target.Routes, body)
	if index < 0 {
		return refuse(http.StatusNotFound, "not_found", "route not found")
	}
	target.Routes = slices.Delete(target.Routes, index, index+1)
	return nil
}

func changeIPRange(c *call, target *network) error {
	var body struct {
		IPRange netip.Prefix `json:"ip_range"`
	}
	if err := decode(c, &body); err != nil {
		return err
	}
	if !validNetworkRange(body.IPRange) || !contains(body.IPRange, target.IPRange) {
		return invalid("a network range can only be extended")
	}
	target.IPRange = body.IPRange
	return nil
}

func changeProtection(c *call, protection map[string]bool) error {
	var body map[string]bool
	if err := decode(c, &body); err != nil {
		return err
	}
	for name, enabled := range body {
		if _, known := protection[name]; !known {
			return invalid("unknown protection %q", name)
		}
		protection[name] = enabled
	}
	return nil
}
