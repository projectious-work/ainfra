package gcemock

import (
	"fmt"
	"maps"
	"net/http"
	"net/netip"
	"path"
	"strconv"
	"strings"
)

const imageProject = "debian-cloud"

// defaults are the values that the API adds to a new resource.
var defaults = map[string]document{
	"networks":  {"mtu": 1460, "networkFirewallPolicyEnforcementOrder": "AFTER_CLASSIC_FIREWALL"},
	"firewalls": {"priority": 1000, "disabled": false, "logConfig": document{"enable": false}},
	"routers":   {},
	"subnetworks": {
		"privateIpGoogleAccess": false, "purpose": "PRIVATE", "stackType": "IPV4_ONLY",
	},
	"instances": {
		"status": "RUNNING", "cpuPlatform": "Intel Broadwell", "deletionProtection": false,
		"canIpForward": false, "startRestricted": false,
		"scheduling": document{"automaticRestart": true, "onHostMaintenance": "MIGRATE", "provisioningModel": "STANDARD"},
	},
}

// PublishImage makes name the newest image of a family of debian-cloud.
func (a *API) PublishImage(family, name string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.images[family] = name
}

func (a *API) image(project, nameOrFamily string) (any, error) {
	for family, name := range a.images {
		if project == imageProject && (nameOrFamily == family || nameOrFamily == name) {
			return document{
				"name": name, "family": family, "diskSizeGb": "10", "status": "READY",
				"selfLink": linkPrefix + "projects/" + imageProject + "/global/images/" + name,
			}, nil
		}
	}
	return nil, notFound("projects/" + project + "/global/images/" + nameOrFamily)
}

func collectionOf(link string) string { return path.Base(path.Dir(link)) }

// relative removes the address of the API from a reference.
func relative(reference any) string {
	text, _ := reference.(string)
	if index := strings.Index(text, "projects/"); index >= 0 {
		return text[index:]
	}
	return text
}

func objects(value any) []document {
	list, _ := value.([]any)
	var result []document
	for _, entry := range list {
		if object, ok := entry.(document); ok {
			result = append(result, object)
		}
	}
	return result
}

func (a *API) find(link string) (document, error) {
	resource, found := a.resources[link]
	if !found {
		return nil, notFound(link)
	}
	return resource, nil
}

func (a *API) insert(r *http.Request, parent, failure string) (any, error) {
	body, err := decode(r)
	if err != nil {
		return nil, err
	}
	collection, name := path.Base(parent), fmt.Sprint(body["name"])
	added, known := defaults[collection]
	if !known {
		return nil, refuse(http.StatusNotImplemented, "notImplemented", "the mock does not simulate %s", collection)
	}
	link := parent + "/" + name
	if _, exists := a.resources[link]; exists {
		return nil, refuse(http.StatusConflict, "alreadyExists", "The resource '%s' already exists", link)
	}
	resource := maps.Clone(added)
	maps.Copy(resource, body)
	resource["id"], resource["selfLink"] = strconv.Itoa(a.newID()), linkPrefix+link
	resource["creationTimestamp"] = "2026-12-01T00:00:00.000-08:00"
	resource["fingerprint"] = "bW9jaw=="
	for _, reference := range references(resource) {
		if _, err := a.find(reference); err != nil {
			return nil, err
		}
	}
	if failure != "" {
		return a.start("insert", link, failure), nil
	}
	switch collection {
	case "subnetworks":
		prefix, err := netip.ParsePrefix(fmt.Sprint(resource["ipCidrRange"]))
		if err != nil {
			return nil, refuse(http.StatusBadRequest, "invalid", "invalid ipCidrRange: %v", err)
		}
		resource["gatewayAddress"] = prefix.Addr().Next().String()
	case "instances":
		if err := a.boot(resource, link); err != nil {
			return nil, err
		}
	}
	a.resources[link] = resource
	return a.start("insert", link, ""), nil
}

// boot creates the disks and addresses of a new instance.
func (a *API) boot(instance document, link string) error {
	instance["zone"] = linkPrefix + path.Dir(path.Dir(link))
	instance["labelFingerprint"] = "bW9jaw=="
	for _, field := range []string{"metadata", "tags"} {
		if value, ok := instance[field].(document); ok {
			value["fingerprint"] = "bW9jaw=="
		}
	}
	for _, disk := range objects(instance["disks"]) {
		parameters, ok := disk["initializeParams"].(document)
		if !ok {
			return refuse(http.StatusNotImplemented, "notImplemented", "the mock only creates new disks")
		}
		source := relative(parameters["sourceImage"])
		parts := strings.Split(source, "/")
		if len(parts) < 2 {
			return refuse(http.StatusBadRequest, "invalid", "invalid image %q", source)
		}
		found, err := a.image(parts[1], path.Base(source))
		if err != nil {
			return err
		}
		disk["source"] = linkPrefix + path.Dir(path.Dir(link)) + "/disks/" + path.Base(link)
		a.resources[relative(disk["source"])] = document{
			"name": path.Base(link), "selfLink": disk["source"], "type": parameters["diskType"],
			"sizeGb": parameters["diskSizeGb"], "labels": parameters["labels"], "status": "READY",
			"sourceImage": found.(document)["selfLink"], "labelFingerprint": "bW9jaw==",
		}
		delete(disk, "initializeParams")
	}
	for index, nic := range objects(instance["networkInterfaces"]) {
		subnetwork, err := a.find(relative(nic["subnetwork"]))
		if err != nil {
			return err
		}
		nic["name"], nic["network"], nic["stackType"] = fmt.Sprintf("nic%d", index), subnetwork["network"], "IPV4_ONLY"
		nic["networkIP"] = a.freeAddress(subnetwork)
		for _, access := range objects(nic["accessConfigs"]) {
			access["natIP"] = fmt.Sprintf("203.0.113.%d", a.newID()%250+1)
			access["networkTier"] = "PREMIUM"
		}
	}
	return nil
}

// freeAddress skips the network address and the gateway, as Google Cloud does.
func (a *API) freeAddress(subnetwork document) string {
	used := map[string]bool{fmt.Sprint(subnetwork["gatewayAddress"]): true}
	for _, resource := range a.resources {
		for _, nic := range objects(resource["networkInterfaces"]) {
			used[fmt.Sprint(nic["networkIP"])] = true
		}
	}
	address := netip.MustParseAddr(fmt.Sprint(subnetwork["gatewayAddress"]))
	for used[address.String()] {
		address = address.Next()
	}
	return address.String()
}

func (a *API) patch(r *http.Request, link, failure string) (any, error) {
	resource, err := a.find(link)
	if err != nil {
		return nil, err
	}
	body, err := decode(r)
	if err != nil {
		return nil, err
	}
	for _, reference := range references(body) {
		if _, err := a.find(reference); err != nil {
			return nil, err
		}
	}
	if failure == "" {
		maps.Copy(resource, body)
	}
	return a.start("patch", link, failure), nil
}

func (a *API) setMetadata(r *http.Request, link, failure string) (any, error) {
	instance, err := a.find(link)
	if err != nil {
		return nil, err
	}
	body, err := decode(r)
	if err != nil {
		return nil, err
	}
	if failure == "" {
		body["fingerprint"] = "bW9jaw=="
		instance["metadata"] = body
	}
	return a.start("setMetadata", link, failure), nil
}

func (a *API) remove(link, failure string) (any, error) {
	resource, err := a.find(link)
	if err != nil {
		return nil, err
	}
	for user, other := range a.resources {
		for _, reference := range references(other) {
			if reference == link {
				return nil, refuse(http.StatusBadRequest, "resourceInUseByAnotherResource",
					"The resource '%s' is already being used by '%s'", link, user)
			}
		}
	}
	if failure == "" {
		for _, disk := range objects(resource["disks"]) {
			if disk["autoDelete"] == true {
				delete(a.resources, relative(disk["source"]))
			}
		}
		delete(a.resources, link)
	}
	return a.start("delete", link, failure), nil
}

// references lists the networks and subnetworks that a resource uses.
func references(resource document) []string {
	var result []string
	add := func(value any) {
		if link := relative(value); link != "" {
			result = append(result, link)
		}
	}
	add(resource["network"])
	for _, nic := range objects(resource["networkInterfaces"]) {
		add(nic["subnetwork"])
	}
	for _, nat := range objects(resource["nats"]) {
		for _, subnetwork := range objects(nat["subnetworks"]) {
			add(subnetwork["name"])
		}
	}
	return result
}
