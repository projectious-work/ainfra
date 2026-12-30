package app

import "github.com/projectious-work/ainfra/internal/security"

var tofuBaseEnvironment = []string{
	"HOME",
	"PATH",
	"SSL_CERT_DIR",
	"SSL_CERT_FILE",
}

// buildTofuEnvironment serves templates that declare no credential slot.
func buildTofuEnvironment(parent []string) (security.Environment, error) {
	return security.BuildEnvironment(parent, append([]string{"HCLOUD_TOKEN"}, tofuBaseEnvironment...),
		map[string]string{"TF_IN_AUTOMATION": "1"})
}

func buildTofuBaseEnvironment(parent []string) (security.Environment, error) {
	return security.BuildEnvironment(parent, tofuBaseEnvironment,
		map[string]string{"TF_IN_AUTOMATION": "1"})
}
