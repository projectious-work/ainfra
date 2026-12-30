package hcloudmock

import "net/http"

type placementGroup struct {
	identity
	Type string `json:"type"`
}

type placementGroupView struct {
	placementGroup
	Servers []int64 `json:"servers"`
}

func (a *API) placementGroupView(group *placementGroup) any {
	return placementGroupView{*group, a.serverIDs(func(s *server) bool { return s.placementGroup == group.ID })}
}

func (a *API) registerPlacementGroups() {
	groups := collection[*placementGroup]{
		path: "placement_groups", singular: "placement_group",
		items: func() []*placementGroup { return a.project.placementGroups },
		view:  a.placementGroupView,
	}
	groups.register(a)
	a.handle("POST /v1/placement_groups", func(c *call) (int, any, error) {
		var body struct {
			Name   string            `json:"name"`
			Type   string            `json:"type"`
			Labels map[string]string `json:"labels"`
		}
		if err := decode(c, &body); err != nil {
			return 0, nil, err
		}
		if err := requireUniqueName(a.project.placementGroups, body.Name, 0); err != nil {
			return 0, nil, err
		}
		if body.Type != "spread" {
			return 0, nil, invalid("invalid input in field 'type'")
		}
		group := &placementGroup{identity: a.newIdentity(body.Name, body.Labels), Type: body.Type}
		a.project.placementGroups = append(a.project.placementGroups, group)
		return http.StatusCreated, map[string]any{"placement_group": a.placementGroupView(group), "action": nil}, nil
	})
	a.handle("DELETE /v1/placement_groups/{id}", func(c *call) (int, any, error) {
		group, err := groups.lookup(c)
		if err != nil {
			return 0, nil, err
		}
		for _, member := range a.project.servers {
			if member.placementGroup == group.ID {
				member.placementGroup = 0
			}
		}
		a.project.placementGroups = remove(a.project.placementGroups, group.ID)
		return http.StatusNoContent, nil, nil
	})
}
