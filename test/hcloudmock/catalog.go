package hcloudmock

import (
	"net/http"
	"slices"
	"strconv"
	"time"
)

type location struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Country     string  `json:"country"`
	City        string  `json:"city"`
	Latitude    float64 `json:"latitude"`
	Longitude   float64 `json:"longitude"`
	NetworkZone string  `json:"network_zone"`
}

type serverType struct {
	ID           int64                `json:"id"`
	Name         string               `json:"name"`
	Description  string               `json:"description"`
	Category     string               `json:"category"`
	Cores        int                  `json:"cores"`
	Memory       float64              `json:"memory"`
	Disk         int                  `json:"disk"`
	StorageType  string               `json:"storage_type"`
	CPUType      string               `json:"cpu_type"`
	Architecture string               `json:"architecture"`
	Prices       []any                `json:"prices"`
	Deprecated   bool                 `json:"deprecated"`
	Deprecation  *struct{}            `json:"deprecation"`
	Locations    []serverTypeLocation `json:"locations"`
}

type serverTypeLocation struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	Recommended bool      `json:"recommended"`
	Available   bool      `json:"available"`
	Deprecation *struct{} `json:"deprecation"`
}

type image struct {
	ID           int64             `json:"id"`
	Type         string            `json:"type"`
	Status       string            `json:"status"`
	Name         string            `json:"name"`
	Description  string            `json:"description"`
	ImageSize    *float64          `json:"image_size"`
	DiskSize     float64           `json:"disk_size"`
	Created      time.Time         `json:"created"`
	CreatedFrom  *struct{}         `json:"created_from"`
	BoundTo      *int64            `json:"bound_to"`
	OSFlavor     string            `json:"os_flavor"`
	OSVersion    string            `json:"os_version"`
	Architecture string            `json:"architecture"`
	RapidDeploy  bool              `json:"rapid_deploy"`
	Protection   map[string]bool   `json:"protection"`
	Deprecated   *time.Time        `json:"deprecated"`
	Deleted      *time.Time        `json:"deleted"`
	Labels       map[string]string `json:"labels"`
}

func locations() []location {
	return []location{
		{ID: 1, Name: "fsn1", Description: "Falkenstein DC Park 1", Country: "DE", City: "Falkenstein", NetworkZone: "eu-central"},
		{ID: 2, Name: "nbg1", Description: "Nuremberg DC Park 1", Country: "DE", City: "Nuremberg", NetworkZone: "eu-central"},
		{ID: 3, Name: "hel1", Description: "Helsinki DC Park 1", Country: "FI", City: "Helsinki", NetworkZone: "eu-central"},
	}
}

func serverTypes() []serverType {
	var offered []serverTypeLocation
	for _, site := range locations() {
		offered = append(offered, serverTypeLocation{ID: site.ID, Name: site.Name, Available: true})
	}
	define := func(id int64, name, architecture string, cores int, memory float64, disk int) serverType {
		return serverType{
			ID: id, Name: name, Description: name, Category: "Shared vCPU", Cores: cores, Memory: memory,
			Disk: disk, StorageType: "local", CPUType: "shared", Architecture: architecture,
			Prices: []any{}, Locations: offered,
		}
	}
	return []serverType{
		define(101, "cx23", "x86", 2, 4, 40),
		define(102, "cx33", "x86", 4, 8, 80),
		define(103, "cx43", "x86", 8, 16, 160),
		define(201, "cax11", "arm", 2, 4, 40),
		define(202, "cax21", "arm", 4, 8, 80),
		define(203, "cax31", "arm", 8, 16, 160),
	}
}

func images() []image {
	define := func(id int64, name, flavor, version, architecture string) image {
		return image{
			ID: id, Type: "system", Status: "available", Name: name, Description: name, DiskSize: 5,
			Created:  time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			OSFlavor: flavor, OSVersion: version, Architecture: architecture, RapidDeploy: true,
			Protection: map[string]bool{"delete": false}, Labels: map[string]string{},
		}
	}
	return []image{
		define(301, "debian-13", "debian", "13", "x86"),
		define(302, "debian-13", "debian", "13", "arm"),
		define(303, "debian-12", "debian", "12", "x86"),
		define(304, "debian-12", "debian", "12", "arm"),
		define(305, "ubuntu-24.04", "ubuntu", "24.04", "x86"),
		define(306, "ubuntu-24.04", "ubuntu", "24.04", "arm"),
	}
}

func registerReadOnly[T any](a *API, path, singular string, items []T, describe func(T) (id int64, name, architecture string)) {
	a.handle("GET /v1/"+path, func(c *call) (int, any, error) {
		query := c.URL.Query()
		var selected []T
		for _, item := range items {
			_, name, architecture := describe(item)
			if query.Has("name") && query.Get("name") != name ||
				query.Has("architecture") && !slices.Contains(query["architecture"], architecture) {
				continue
			}
			selected = append(selected, item)
		}
		return page(query, path, selected, func(item T) any { return item })
	})
	a.handle("GET /v1/"+path+"/{id}", func(c *call) (int, any, error) {
		wanted, err := pathID(c)
		if err != nil {
			return 0, nil, err
		}
		for _, item := range items {
			if id, _, _ := describe(item); id == wanted {
				return http.StatusOK, map[string]any{singular: item}, nil
			}
		}
		return 0, nil, notFound(singular, wanted)
	})
}

func (a *API) registerCatalog() {
	registerReadOnly(a, "locations", "location", locations(),
		func(item location) (int64, string, string) { return item.ID, item.Name, "" })
	registerReadOnly(a, "server_types", "server_type", serverTypes(),
		func(item serverType) (int64, string, string) { return item.ID, item.Name, "" })
	registerReadOnly(a, "images", "image", images(),
		func(item image) (int64, string, string) { return item.ID, item.Name, item.Architecture })
}

// reference is an "ID or name" value, sent as a JSON number or string.
type reference string

// UnmarshalJSON accepts both the numeric and the string form.
func (r *reference) UnmarshalJSON(contents []byte) error {
	text := string(contents)
	if unquoted, err := strconv.Unquote(text); err == nil {
		text = unquoted
	}
	*r = reference(text)
	return nil
}

func (r reference) matches(id int64, name string) bool {
	return string(r) == name || string(r) == strconv.FormatInt(id, 10)
}
