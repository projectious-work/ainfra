package hcloudmock

import (
	"net/http"
	"net/netip"
	"slices"
)

type firewall struct {
	identity
	Rules []firewallRule `json:"rules"`
}

type firewallRule struct {
	Direction      string         `json:"direction"`
	SourceIPs      []netip.Prefix `json:"source_ips"`
	DestinationIPs []netip.Prefix `json:"destination_ips"`
	Protocol       string         `json:"protocol"`
	Port           *string        `json:"port"`
	Description    *string        `json:"description"`
}

type firewallTarget struct {
	Type   string      `json:"type"`
	Server *identifier `json:"server,omitempty"`
}

type identifier struct {
	ID int64 `json:"id"`
}

type firewallView struct {
	firewall
	AppliedTo []firewallTarget `json:"applied_to"`
}

func (a *API) firewallView(wall *firewall) any {
	view := firewallView{firewall: *wall, AppliedTo: []firewallTarget{}}
	for _, id := range a.serverIDs(func(s *server) bool { return slices.Contains(s.firewalls, wall.ID) }) {
		view.AppliedTo = append(view.AppliedTo, firewallTarget{Type: "server", Server: &identifier{id}})
	}
	return view
}

func (a *API) registerFirewalls() {
	walls := collection[*firewall]{
		path: "firewalls", singular: "firewall",
		items: func() []*firewall { return a.project.firewalls },
		view:  a.firewallView,
	}
	walls.register(a)
	a.handle("POST /v1/firewalls", a.createFirewall)
	a.handle("DELETE /v1/firewalls/{id}", func(c *call) (int, any, error) {
		wall, err := walls.lookup(c)
		if err != nil {
			return 0, nil, err
		}
		for _, candidate := range a.project.servers {
			if slices.Contains(candidate.firewalls, wall.ID) {
				return 0, nil, refuse(http.StatusConflict, "resource_in_use", "firewall is still applied to a server")
			}
		}
		a.project.firewalls = remove(a.project.firewalls, wall.ID)
		return http.StatusNoContent, nil, nil
	})
	operations := map[string]func(*call, *firewall) error{
		"set_rules":             setRules,
		"apply_to_resources":    a.applyFirewall,
		"remove_from_resources": a.removeFirewall,
	}
	for name, operate := range operations {
		a.handle("POST /v1/firewalls/{id}/actions/"+name, func(c *call) (int, any, error) {
			wall, err := walls.lookup(c)
			if err != nil {
				return 0, nil, err
			}
			if err := operate(c, wall); err != nil {
				return 0, nil, err
			}
			started := a.startAction(c, name, actionResource{wall.ID, "firewall"})
			return http.StatusCreated, map[string]any{"actions": []*action{started}}, nil
		})
	}
}

func (a *API) createFirewall(c *call) (int, any, error) {
	var body struct {
		Name    string            `json:"name"`
		Labels  map[string]string `json:"labels"`
		Rules   []firewallRule    `json:"rules"`
		ApplyTo []firewallTarget  `json:"apply_to"`
	}
	if err := decode(c, &body); err != nil {
		return 0, nil, err
	}
	if err := requireUniqueName(a.project.firewalls, body.Name, 0); err != nil {
		return 0, nil, err
	}
	rules, err := normalizeRules(body.Rules)
	if err != nil {
		return 0, nil, err
	}
	servers, err := a.targetedServers(body.ApplyTo)
	if err != nil {
		return 0, nil, err
	}
	wall := &firewall{identity: a.newIdentity(body.Name, body.Labels), Rules: rules}
	a.project.firewalls = append(a.project.firewalls, wall)
	actions := []*action{}
	for _, target := range servers {
		target.firewalls = append(target.firewalls, wall.ID)
		actions = append(actions, a.startAction(c, "apply_firewall",
			actionResource{wall.ID, "firewall"}, actionResource{target.ID, "server"}))
	}
	return http.StatusCreated, map[string]any{"firewall": a.firewallView(wall), "actions": actions}, nil
}

func normalizeRules(rules []firewallRule) ([]firewallRule, error) {
	normalized := []firewallRule{}
	for index, rule := range rules {
		needsPort := rule.Protocol == "tcp" || rule.Protocol == "udp"
		knownProtocol := needsPort || slices.Contains([]string{"icmp", "esp", "gre"}, rule.Protocol)
		addresses := rule.SourceIPs
		if rule.Direction == "out" {
			addresses = rule.DestinationIPs
		}
		if rule.Direction != "in" && rule.Direction != "out" || !knownProtocol ||
			needsPort != (rule.Port != nil) || len(addresses) == 0 {
			return nil, invalid("invalid input in field 'rules[%d]'", index)
		}
		for _, prefix := range addresses {
			if prefix != prefix.Masked() {
				return nil, invalid("rules[%d]: %s has host bits set", index, prefix)
			}
		}
		rule.SourceIPs = append([]netip.Prefix{}, rule.SourceIPs...)
		rule.DestinationIPs = append([]netip.Prefix{}, rule.DestinationIPs...)
		normalized = append(normalized, rule)
	}
	return normalized, nil
}

func setRules(c *call, wall *firewall) error {
	var body struct {
		Rules []firewallRule `json:"rules"`
	}
	if err := decode(c, &body); err != nil {
		return err
	}
	rules, err := normalizeRules(body.Rules)
	if err != nil {
		return err
	}
	wall.Rules = rules
	return nil
}

func (a *API) targetedServers(targets []firewallTarget) ([]*server, error) {
	var servers []*server
	for _, target := range targets {
		if target.Type != "server" || target.Server == nil {
			return nil, invalid("the mock applies firewalls to servers only")
		}
		found, err := find(a.project.servers, "server", target.Server.ID)
		if err != nil {
			return nil, err
		}
		servers = append(servers, found)
	}
	return servers, nil
}

func (a *API) applyFirewall(c *call, wall *firewall) error {
	var body struct {
		ApplyTo []firewallTarget `json:"apply_to"`
	}
	if err := decode(c, &body); err != nil {
		return err
	}
	servers, err := a.targetedServers(body.ApplyTo)
	if err != nil {
		return err
	}
	for _, target := range servers {
		if slices.Contains(target.firewalls, wall.ID) {
			return refuse(http.StatusUnprocessableEntity, "firewall_already_applied", "firewall is already applied")
		}
	}
	for _, target := range servers {
		target.firewalls = append(target.firewalls, wall.ID)
	}
	return nil
}

func (a *API) removeFirewall(c *call, wall *firewall) error {
	var body struct {
		RemoveFrom []firewallTarget `json:"remove_from"`
	}
	if err := decode(c, &body); err != nil {
		return err
	}
	servers, err := a.targetedServers(body.RemoveFrom)
	if err != nil {
		return err
	}
	for _, target := range servers {
		target.firewalls = slices.DeleteFunc(target.firewalls, func(id int64) bool { return id == wall.ID })
	}
	return nil
}
