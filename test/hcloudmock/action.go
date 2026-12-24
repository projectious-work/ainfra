package hcloudmock

import (
	"net/http"
	"slices"
	"strconv"
	"time"
)

type action struct {
	ID        int64             `json:"id"`
	Command   string            `json:"command"`
	Status    string            `json:"status"`
	Progress  int               `json:"progress"`
	Started   time.Time         `json:"started"`
	Finished  *time.Time        `json:"finished"`
	Resources []actionResource  `json:"resources"`
	Error     map[string]string `json:"error"`

	pollsLeft int
	fails     bool
}

type actionResource struct {
	ID   int64  `json:"id"`
	Type string `json:"type"`
}

// startAction records an action. Its effect is visible at once; only the
// reported progress is delayed, which is what API clients wait for.
func (a *API) startAction(c *call, command string, resources ...actionResource) *action {
	started := &action{
		ID: a.newID(), Command: command, Status: "running", Resources: resources,
		Started:   a.options.Now().UTC().Truncate(time.Second),
		pollsLeft: a.options.ActionPolls, fails: c.failAction,
	}
	a.project.actions = append(a.project.actions, started)
	a.settle(started)
	return started
}

func (a *API) settle(pending *action) {
	if pending.Status != "running" || pending.pollsLeft > 0 {
		return
	}
	finished := a.options.Now().UTC().Truncate(time.Second)
	pending.Finished, pending.Progress, pending.Status = &finished, 100, "success"
	if pending.fails {
		pending.Status = "error"
		pending.Error = map[string]string{"code": "action_failed", "message": "injected action failure"}
	}
}

// poll renders an action for a client and moves it one step forward.
func (a *API) poll(pending *action) any {
	a.settle(pending)
	snapshot := *pending
	if pending.pollsLeft > 0 {
		pending.pollsLeft--
	}
	return snapshot
}

func (a *API) registerActions() {
	a.handle("GET /v1/actions", func(c *call) (int, any, error) {
		wanted := c.URL.Query()["id"]
		var selected []*action
		for _, candidate := range a.project.actions {
			if len(wanted) == 0 || slices.Contains(wanted, strconv.FormatInt(candidate.ID, 10)) {
				selected = append(selected, candidate)
			}
		}
		return page(c.URL.Query(), "actions", selected, a.poll)
	})
	a.handle("GET /v1/actions/{id}", func(c *call) (int, any, error) {
		id, err := pathID(c)
		if err != nil {
			return 0, nil, err
		}
		for _, candidate := range a.project.actions {
			if candidate.ID == id {
				return http.StatusOK, map[string]any{"action": a.poll(candidate)}, nil
			}
		}
		return 0, nil, notFound("action", id)
	})
}
