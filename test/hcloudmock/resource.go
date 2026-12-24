package hcloudmock

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	defaultPageSize = 25
	maximumPageSize = 50
)

// identity holds the fields that every labelled resource shares.
type identity struct {
	ID      int64             `json:"id"`
	Name    string            `json:"name"`
	Labels  map[string]string `json:"labels"`
	Created time.Time         `json:"created"`
}

func (i *identity) self() *identity { return i }

type resource interface{ self() *identity }

func (a *API) newIdentity(name string, labels map[string]string) identity {
	if labels == nil {
		labels = map[string]string{}
	}
	return identity{ID: a.newID(), Name: name, Labels: labels, Created: a.options.Now().UTC().Truncate(time.Second)}
}

func requireUniqueName[T resource](items []T, name string, except int64) error {
	if name == "" {
		return invalid("invalid input in field 'name'")
	}
	for _, item := range items {
		if item.self().Name == name && item.self().ID != except {
			return refuse(http.StatusConflict, "uniqueness_error", "name %q is already used", name)
		}
	}
	return nil
}

func find[T resource](items []T, kind string, id int64) (T, error) {
	for _, item := range items {
		if item.self().ID == id {
			return item, nil
		}
	}
	var none T
	return none, notFound(kind, id)
}

func remove[T resource](items []T, id int64) []T {
	return slices.DeleteFunc(items, func(item T) bool { return item.self().ID == id })
}

// collection registers the operations that all resource kinds share. Rendering
// goes through view so that references between resources are always current.
type collection[T resource] struct {
	path, singular string
	items          func() []T
	view           func(T) any
}

func (s collection[T]) register(a *API) {
	base := "/v1/" + s.path
	a.handle("GET "+base, func(c *call) (int, any, error) {
		matching, err := filter(s.items(), c.URL.Query())
		if err != nil {
			return 0, nil, err
		}
		return page(c.URL.Query(), s.path, matching, s.view)
	})
	a.handle("GET "+base+"/{id}", func(c *call) (int, any, error) {
		item, err := s.lookup(c)
		if err != nil {
			return 0, nil, err
		}
		return http.StatusOK, map[string]any{s.singular: s.view(item)}, nil
	})
	a.handle("PUT "+base+"/{id}", func(c *call) (int, any, error) {
		item, err := s.lookup(c)
		if err != nil {
			return 0, nil, err
		}
		var update struct {
			Name   *string            `json:"name"`
			Labels *map[string]string `json:"labels"`
		}
		if err := decode(c, &update); err != nil {
			return 0, nil, err
		}
		if update.Name != nil {
			if err := requireUniqueName(s.items(), *update.Name, item.self().ID); err != nil {
				return 0, nil, err
			}
			item.self().Name = *update.Name
		}
		if update.Labels != nil && *update.Labels != nil {
			item.self().Labels = *update.Labels
		}
		return http.StatusOK, map[string]any{s.singular: s.view(item)}, nil
	})
}

func (s collection[T]) lookup(c *call) (T, error) {
	id, err := pathID(c)
	if err != nil {
		var none T
		return none, err
	}
	return find(s.items(), s.singular, id)
}

func filter[T resource](items []T, query url.Values) ([]T, error) {
	matches, err := parseLabelSelector(query.Get("label_selector"))
	if err != nil {
		return nil, err
	}
	var selected []T
	for _, item := range items {
		if query.Has("name") && query.Get("name") != item.self().Name || !matches(item.self().Labels) {
			continue
		}
		selected = append(selected, item)
	}
	return selected, nil
}

// parseLabelSelector supports the equality, inequality, and existence forms.
func parseLabelSelector(selector string) (func(map[string]string) bool, error) {
	var terms []func(map[string]string) bool
	for _, term := range strings.Split(selector, ",") {
		term = strings.TrimSpace(term)
		switch key, value, equality := strings.Cut(term, "="); {
		case term == "" && selector == "":
		case term == "" || strings.ContainsAny(term, "() "):
			return nil, invalid("unsupported label selector %q", selector)
		case equality && strings.HasSuffix(key, "!"):
			key = strings.TrimSuffix(key, "!")
			terms = append(terms, func(labels map[string]string) bool { return labels[key] != value })
		case equality:
			value = strings.TrimPrefix(value, "=")
			terms = append(terms, func(labels map[string]string) bool {
				actual, found := labels[key]
				return found && actual == value
			})
		case strings.HasPrefix(term, "!"):
			terms = append(terms, func(labels map[string]string) bool {
				_, found := labels[term[1:]]
				return !found
			})
		default:
			terms = append(terms, func(labels map[string]string) bool {
				_, found := labels[term]
				return found
			})
		}
	}
	return func(labels map[string]string) bool {
		for _, matches := range terms {
			if !matches(labels) {
				return false
			}
		}
		return true
	}, nil
}

// page renders one page of a collection with the pagination metadata.
func page[T any](query url.Values, key string, items []T, view func(T) any) (int, any, error) {
	number, err := positive(query, "page", 1)
	if err != nil {
		return 0, nil, err
	}
	size, err := positive(query, "per_page", defaultPageSize)
	if err != nil {
		return 0, nil, err
	}
	size = min(size, maximumPageSize)
	last := max(1, (len(items)+size-1)/size)
	rendered := []any{}
	if number <= last {
		start := (number - 1) * size
		for _, item := range items[start:min(start+size, len(items))] {
			rendered = append(rendered, view(item))
		}
	}
	pagination := map[string]any{
		"page": number, "per_page": size, "last_page": last, "total_entries": len(items),
		"previous_page": nil, "next_page": nil,
	}
	if number > 1 {
		pagination["previous_page"] = number - 1
	}
	if number < last {
		pagination["next_page"] = number + 1
	}
	return http.StatusOK, map[string]any{key: rendered, "meta": map[string]any{"pagination": pagination}}, nil
}

func positive(query url.Values, name string, fallback int) (int, error) {
	if !query.Has(name) {
		return fallback, nil
	}
	value, err := strconv.Atoi(query.Get(name))
	if err != nil || value < 1 {
		return 0, invalid("invalid value for %q", name)
	}
	return value, nil
}
