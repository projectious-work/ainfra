package hcloudmock

import (
	"fmt"
	"net/http"
	"net/netip"
	"slices"
)

const maximumServers = 200

type server struct {
	identity
	Status          string          `json:"status"`
	Location        location        `json:"location"`
	Image           image           `json:"image"`
	ServerType      serverType      `json:"server_type"`
	PrimaryDiskSize int             `json:"primary_disk_size"`
	Protection      map[string]bool `json:"protection"`

	attachments    []*attachment
	firewalls      []int64
	placementGroup int64
	ipv4, ipv6     map[string]any
}

type attachment struct {
	Network    int64      `json:"network"`
	IP         netip.Addr `json:"ip"`
	AliasIPs   []string   `json:"alias_ips"`
	MACAddress string     `json:"mac_address"`
}

type serverView struct {
	server
	PublicNet       map[string]any `json:"public_net"`
	PrivateNet      []*attachment  `json:"private_net"`
	PlacementGroup  any            `json:"placement_group"`
	Volumes         []int64        `json:"volumes"`
	LoadBalancers   []int64        `json:"load_balancers"`
	ISO             *struct{}      `json:"iso"`
	BackupWindow    *string        `json:"backup_window"`
	RescueEnabled   bool           `json:"rescue_enabled"`
	Locked          bool           `json:"locked"`
	IncludedTraffic int64          `json:"included_traffic"`
	OutgoingTraffic int64          `json:"outgoing_traffic"`
	IngoingTraffic  int64          `json:"ingoing_traffic"`
}

func (s *server) attachment(network int64) *attachment {
	for _, candidate := range s.attachments {
		if candidate.Network == network {
			return candidate
		}
	}
	return nil
}

func (s *server) detach(network int64) {
	s.attachments = slices.DeleteFunc(s.attachments, func(a *attachment) bool { return a.Network == network })
}

func (a *API) serverIDs(matches func(*server) bool) []int64 {
	ids := []int64{}
	for _, candidate := range a.project.servers {
		if matches(candidate) {
			ids = append(ids, candidate.ID)
		}
	}
	return ids
}

func (a *API) serverView(s *server) any {
	walls := []map[string]any{}
	for _, id := range s.firewalls {
		walls = append(walls, map[string]any{"id": id, "status": "applied"})
	}
	view := serverView{
		server: *s,
		PublicNet: map[string]any{
			"ipv4": s.ipv4, "ipv6": s.ipv6, "floating_ips": []int64{}, "firewalls": walls,
		},
		PrivateNet: append([]*attachment{}, s.attachments...),
		Volumes:    []int64{}, LoadBalancers: []int64{},
	}
	if group, err := find(a.project.placementGroups, "placement_group", s.placementGroup); err == nil {
		view.PlacementGroup = a.placementGroupView(group)
	}
	return view
}

func (a *API) registerServers() {
	servers := collection[*server]{
		path: "servers", singular: "server",
		items: func() []*server { return a.project.servers },
		view:  a.serverView,
	}
	servers.register(a)
	a.handle("POST /v1/servers", a.createServer)
	a.handle("DELETE /v1/servers/{id}", func(c *call) (int, any, error) {
		target, err := servers.lookup(c)
		if err != nil {
			return 0, nil, err
		}
		if target.Protection["delete"] {
			return 0, nil, refuse(http.StatusLocked, "protected", "server deletion is protected")
		}
		a.project.servers = remove(a.project.servers, target.ID)
		started := a.startAction(c, "delete_server", actionResource{target.ID, "server"})
		return http.StatusOK, map[string]any{"action": started}, nil
	})
	power := func(status string) func(*call, *server) error {
		return func(_ *call, target *server) error {
			target.Status = status
			return nil
		}
	}
	operations := map[string]func(*call, *server) error{
		"poweron": power("running"), "reboot": power("running"), "reset": power("running"),
		"poweroff": power("off"), "shutdown": power("off"),
		"attach_to_network": a.attachToNetwork, "detach_from_network": detachFromNetwork,
		"change_type":                 changeType,
		"add_to_placement_group":      a.addToPlacementGroup,
		"remove_from_placement_group": removeFromPlacementGroup,
		"change_protection": func(c *call, target *server) error {
			return changeProtection(c, target.Protection)
		},
	}
	for name, operate := range operations {
		a.handle("POST /v1/servers/{id}/actions/"+name, func(c *call) (int, any, error) {
			target, err := servers.lookup(c)
			if err != nil {
				return 0, nil, err
			}
			if err := operate(c, target); err != nil {
				return 0, nil, err
			}
			started := a.startAction(c, name, actionResource{target.ID, "server"})
			return http.StatusCreated, map[string]any{"action": started}, nil
		})
	}
}

type serverRequest struct {
	Name             string            `json:"name"`
	Location         string            `json:"location"`
	ServerType       reference         `json:"server_type"`
	Image            reference         `json:"image"`
	Labels           map[string]string `json:"labels"`
	SSHKeys          []int64           `json:"ssh_keys"`
	Networks         []int64           `json:"networks"`
	Volumes          []int64           `json:"volumes"`
	StartAfterCreate *bool             `json:"start_after_create"`
	PlacementGroup   int64             `json:"placement_group"`
	Firewalls        []struct {
		Firewall int64 `json:"firewall"`
	} `json:"firewalls"`
	PublicNet *struct {
		EnableIPv4 bool  `json:"enable_ipv4"`
		EnableIPv6 bool  `json:"enable_ipv6"`
		IPv4       int64 `json:"ipv4"`
		IPv6       int64 `json:"ipv6"`
	} `json:"public_net"`
}

func (a *API) createServer(c *call) (int, any, error) {
	var body serverRequest
	if err := decode(c, &body); err != nil {
		return 0, nil, err
	}
	created, err := a.buildServer(body)
	if err != nil {
		return 0, nil, err
	}
	created.identity = a.newIdentity(body.Name, body.Labels)
	a.assignPublicAddresses(created, body)
	a.project.servers = append(a.project.servers, created)

	next := []*action{}
	if created.Status == "running" {
		next = append(next, a.startAction(&call{Request: c.Request}, "start_server", actionResource{created.ID, "server"}))
	}
	response := map[string]any{
		"server":        a.serverView(created),
		"action":        a.startAction(c, "create_server", actionResource{created.ID, "server"}),
		"next_actions":  next,
		"root_password": nil,
	}
	if len(body.SSHKeys) == 0 {
		response["root_password"] = "mock-root-password"
	}
	return http.StatusCreated, response, nil
}

// buildServer validates a creation request and every reference in it.
func (a *API) buildServer(body serverRequest) (*server, error) {
	if err := requireUniqueName(a.project.servers, body.Name, 0); err != nil {
		return nil, err
	}
	if len(a.project.servers) >= maximumServers {
		return nil, refuse(http.StatusForbidden, "resource_limit_exceeded", "server limit exceeded")
	}
	if len(body.Volumes) > 0 {
		return nil, invalid("the mock does not simulate volumes")
	}
	size, err := findServerType(body.ServerType)
	if err != nil {
		return nil, err
	}
	created := &server{
		Status: "running", ServerType: size, PrimaryDiskSize: size.Disk, placementGroup: body.PlacementGroup,
		Protection: map[string]bool{"delete": false, "rebuild": false},
	}
	if body.StartAfterCreate != nil && !*body.StartAfterCreate {
		created.Status = "off"
	}
	if created.Image, err = findImage(body.Image, size.Architecture); err != nil {
		return nil, err
	}
	if body.Location == "" {
		body.Location = "fsn1"
	}
	sites := locations()
	site := slices.IndexFunc(sites, func(l location) bool { return l.Name == body.Location })
	if site < 0 {
		return nil, invalid("unknown location %q", body.Location)
	}
	created.Location = sites[site]
	for _, id := range body.SSHKeys {
		if _, err := find(a.project.sshKeys, "ssh_key", id); err != nil {
			return nil, err
		}
	}
	for _, wanted := range body.Firewalls {
		if _, err := find(a.project.firewalls, "firewall", wanted.Firewall); err != nil {
			return nil, err
		}
		created.firewalls = append(created.firewalls, wanted.Firewall)
	}
	if body.PlacementGroup != 0 {
		if _, err := a.joinablePlacementGroup(body.PlacementGroup); err != nil {
			return nil, err
		}
	}
	for _, id := range body.Networks {
		if err := a.attach(created, id, netip.Addr{}); err != nil {
			return nil, err
		}
	}
	return created, nil
}

func findServerType(wanted reference) (serverType, error) {
	for _, candidate := range serverTypes() {
		if wanted.matches(candidate.ID, candidate.Name) {
			return candidate, nil
		}
	}
	return serverType{}, invalid("unknown server type %q", wanted)
}

func findImage(wanted reference, architecture string) (image, error) {
	for _, candidate := range images() {
		if wanted.matches(candidate.ID, candidate.Name) && candidate.Architecture == architecture {
			return candidate, nil
		}
	}
	return image{}, invalid("no image %q for architecture %s", wanted, architecture)
}

// assignPublicAddresses uses documentation ranges, so no address is routable.
func (a *API) assignPublicAddresses(created *server, body serverRequest) {
	used := map[string]bool{}
	for _, existing := range a.project.servers {
		if existing.ipv4 != nil {
			used[fmt.Sprint(existing.ipv4["ip"])] = true
		}
	}
	if body.PublicNet == nil || body.PublicNet.EnableIPv4 {
		address := netip.MustParseAddr("203.0.113.1")
		for used[address.String()] {
			address = address.Next()
		}
		created.ipv4 = map[string]any{"id": a.newID(), "ip": address, "blocked": false, "dns_ptr": ""}
	}
	if body.PublicNet == nil || body.PublicNet.EnableIPv6 {
		id := a.newID()
		created.ipv6 = map[string]any{
			"id": id, "ip": fmt.Sprintf("2001:db8:%x:%x::/64", id>>16&0xffff, id&0xffff), "blocked": false, "dns_ptr": []any{},
		}
	}
}

// attach connects a server to a network. An invalid address selects the lowest
// free one.
func (a *API) attach(target *server, networkID int64, requested netip.Addr) error {
	joined, err := find(a.project.networks, "network", networkID)
	if err != nil {
		return err
	}
	if target.attachment(networkID) != nil {
		return refuse(http.StatusConflict, "server_already_attached", "server is already attached to the network")
	}
	used := map[netip.Addr]bool{joined.IPRange.Addr().Next(): true}
	for _, existing := range a.project.servers {
		if attached := existing.attachment(networkID); attached != nil {
			used[attached.IP] = true
		}
	}
	address := requested
	if requested.IsValid() {
		inSubnet := slices.ContainsFunc(joined.Subnets, func(s subnet) bool { return usable(s.IPRange, requested) })
		if !inSubnet || used[requested] {
			return refuse(http.StatusConflict, "ip_not_available", "IP %s is not available", requested)
		}
	} else if address = lowestFree(joined.Subnets, used); !address.IsValid() {
		return refuse(http.StatusConflict, "no_subnet_available", "network has no subnet with a free IP")
	}
	id := a.newID()
	target.attachments = append(target.attachments, &attachment{
		Network: networkID, IP: address, AliasIPs: []string{},
		MACAddress: fmt.Sprintf("86:00:00:%02x:%02x:%02x", id>>16&0xff, id>>8&0xff, id&0xff),
	})
	return nil
}

func lowestFree(subnets []subnet, used map[netip.Addr]bool) netip.Addr {
	for _, candidate := range subnets {
		for address := candidate.IPRange.Addr().Next(); usable(candidate.IPRange, address); address = address.Next() {
			if !used[address] {
				return address
			}
		}
	}
	return netip.Addr{}
}

// usable excludes the network and broadcast addresses of a subnet.
func usable(prefix netip.Prefix, address netip.Addr) bool {
	return address != prefix.Addr() && prefix.Contains(address) && prefix.Contains(address.Next())
}

func (a *API) attachToNetwork(c *call, target *server) error {
	var body struct {
		Network  int64      `json:"network"`
		IP       netip.Addr `json:"ip"`
		AliasIPs []string   `json:"alias_ips"`
	}
	if err := decode(c, &body); err != nil {
		return err
	}
	if len(body.AliasIPs) > 0 {
		return invalid("the mock does not simulate alias IPs")
	}
	return a.attach(target, body.Network, body.IP)
}

func detachFromNetwork(c *call, target *server) error {
	var body struct {
		Network int64 `json:"network"`
	}
	if err := decode(c, &body); err != nil {
		return err
	}
	if target.attachment(body.Network) == nil {
		return notFound("network attachment", body.Network)
	}
	target.detach(body.Network)
	return nil
}

func changeType(c *call, target *server) error {
	var body struct {
		ServerType  reference `json:"server_type"`
		UpgradeDisk bool      `json:"upgrade_disk"`
	}
	if err := decode(c, &body); err != nil {
		return err
	}
	size, err := findServerType(body.ServerType)
	if err != nil {
		return err
	}
	if target.Status != "off" {
		return refuse(http.StatusUnprocessableEntity, "server_not_stopped", "server must be stopped")
	}
	if size.Architecture != target.ServerType.Architecture || size.Disk < target.PrimaryDiskSize {
		return refuse(http.StatusUnprocessableEntity, "invalid_server_type", "server type does not fit this server")
	}
	target.ServerType = size
	if body.UpgradeDisk {
		target.PrimaryDiskSize = size.Disk
	}
	return nil
}

// joinablePlacementGroup enforces the API limit of ten servers per group.
func (a *API) joinablePlacementGroup(id int64) (*placementGroup, error) {
	group, err := find(a.project.placementGroups, "placement_group", id)
	if err != nil {
		return nil, err
	}
	if len(a.serverIDs(func(s *server) bool { return s.placementGroup == id })) >= 10 {
		return nil, refuse(http.StatusConflict, "placement_error", "placement group is full")
	}
	return group, nil
}

func (a *API) addToPlacementGroup(c *call, target *server) error {
	var body struct {
		PlacementGroup int64 `json:"placement_group"`
	}
	if err := decode(c, &body); err != nil {
		return err
	}
	if target.Status != "off" {
		return refuse(http.StatusUnprocessableEntity, "server_not_stopped", "server must be stopped")
	}
	group, err := a.joinablePlacementGroup(body.PlacementGroup)
	if err != nil {
		return err
	}
	target.placementGroup = group.ID
	return nil
}

func removeFromPlacementGroup(_ *call, target *server) error {
	target.placementGroup = 0
	return nil
}
