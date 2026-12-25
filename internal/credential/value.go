package credential

import (
	"context"
	"errors"
)

// ErrDynamic refuses a dynamic secret as the source of a single value.
var ErrDynamic = errors.New("a dynamic secret cannot be used here")

// Value obtains the text of one profile outside of any slot, for example a
// key that ainfra itself uses. No child process receives it.
func Value(ctx context.Context, name string, profiles map[string]Profile, host Host) (string, error) {
	profile, known := profiles[name]
	if !known {
		return "", fail(CodeProfile, "the credential profile %q does not exist", name)
	}
	if profile.Provider == ProviderOpenBao && profile.Engine == engineDynamic {
		return "", ErrDynamic
	}
	broker := &Broker{host: host}
	if profile.Provider == ProviderSOPS {
		tool, err := findSOPS(ctx, host.SOPSPath, host.Parent)
		if err != nil {
			return "", err
		}
		broker.sops = tool
	}
	set := &acquisitionSet{broker: broker}
	found, err := set.source(ctx, name, profile, true, 0)
	if err := errors.Join(err, set.revoke(ctx)); err != nil {
		return "", err
	}
	host.Redactor.Add(found.value)
	value, err := checkValue(found.value, Delivery{})
	if err != nil {
		return "", acquisition(name, err)
	}
	return value, nil
}
