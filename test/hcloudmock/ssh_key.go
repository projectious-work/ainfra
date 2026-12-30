package hcloudmock

import (
	"crypto/md5" // #nosec G501 -- the API identifies SSH keys by their MD5 fingerprint.
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"strings"
)

type sshKey struct {
	identity
	Fingerprint string `json:"fingerprint"`
	PublicKey   string `json:"public_key"`
}

func (a *API) registerSSHKeys() {
	keys := collection[*sshKey]{
		path: "ssh_keys", singular: "ssh_key",
		items: func() []*sshKey { return a.project.sshKeys },
		view:  func(key *sshKey) any { return key },
	}
	keys.register(a)
	a.handle("POST /v1/ssh_keys", a.createSSHKey)
	a.handle("DELETE /v1/ssh_keys/{id}", func(c *call) (int, any, error) {
		key, err := keys.lookup(c)
		if err != nil {
			return 0, nil, err
		}
		a.project.sshKeys = remove(a.project.sshKeys, key.ID)
		return http.StatusNoContent, nil, nil
	})
}

func (a *API) createSSHKey(c *call) (int, any, error) {
	var body struct {
		Name      string            `json:"name"`
		PublicKey string            `json:"public_key"`
		Labels    map[string]string `json:"labels"`
	}
	if err := decode(c, &body); err != nil {
		return 0, nil, err
	}
	if err := requireUniqueName(a.project.sshKeys, body.Name, 0); err != nil {
		return 0, nil, err
	}
	fingerprint, err := sshFingerprint(body.PublicKey)
	if err != nil {
		return 0, nil, err
	}
	for _, key := range a.project.sshKeys {
		if key.Fingerprint == fingerprint {
			return 0, nil, refuse(http.StatusConflict, "uniqueness_error", "SSH key with the same fingerprint already exists")
		}
	}
	key := &sshKey{identity: a.newIdentity(body.Name, body.Labels), Fingerprint: fingerprint, PublicKey: body.PublicKey}
	a.project.sshKeys = append(a.project.sshKeys, key)
	return http.StatusCreated, map[string]any{"ssh_key": key}, nil
}

func sshFingerprint(publicKey string) (string, error) {
	fields := strings.Fields(publicKey)
	if len(fields) < 2 {
		return "", invalid("invalid input in field 'public_key'")
	}
	blob, err := base64.StdEncoding.DecodeString(fields[1])
	if err != nil || !strings.Contains(string(blob), fields[0]) {
		return "", invalid("invalid input in field 'public_key'")
	}
	digest := md5.Sum(blob) // #nosec G401 -- a public identifier, not a security control.
	pairs := make([]string, len(digest))
	for index, value := range digest {
		pairs[index] = hex.EncodeToString([]byte{value})
	}
	return strings.Join(pairs, ":"), nil
}
