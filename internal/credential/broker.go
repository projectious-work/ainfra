package credential

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/projectious-work/ainfra/internal/security"
)

// InterruptGrace is the least time between interrupting and killing an engine.
const InterruptGrace = 30 * time.Second

// expiryMargin is the remaining lifetime at which a running engine is
// interrupted.
const expiryMargin = time.Minute

// Host supplies the facts of the operator's machine.
type Host struct {
	Parent         []string
	SOPSPath       string
	RunsRoot       string
	DeploymentRoot string
	Redactor       *security.Redactor

	margin time.Duration // tests shorten it
}

// redact registers a value before it is checked. A value that is too short is
// refused; registering it would only destroy unrelated text of the result.
func (host Host) redact(value string) {
	if len(value) >= minimumValue {
		host.Redactor.Add(value)
	}
}

// Binding is the non-secret identity of one credential in a plan record.
type Binding struct {
	Slot      string          `json:"slot"`
	Profile   string          `json:"profile"`
	Provider  string          `json:"provider"`
	Engine    string          `json:"engine"`
	Delivery  Delivery        `json:"delivery"`
	Authority json.RawMessage `json:"authority"`
	Version   string          `json:"version,omitempty"`
}

// source is one value with its identity.
type source struct {
	value     string
	version   string
	authority map[string]any
}

// session is one authenticated use of a service: at most one login, one read,
// and one issued credential.
type session interface {
	// found returns the identity and, if the session read it, the value.
	found(profile Profile) (source, error)
	// remaining is the lifetime of an issued credential.
	remaining() time.Duration
	// refresh extends the lifetime where the service allows it.
	refresh(ctx context.Context) error
	// close revokes what ainfra obtained, where the service allows it.
	close(ctx context.Context) error
}

// openSession authenticates and, when read is set, obtains the credential. The
// session is never nil, and the caller closes it also after a failure.
func openSession(ctx context.Context, name string, profile Profile, read bool,
	redactor *security.Redactor,
) (session, error) {
	switch profile.Provider {
	case ProviderGoogleSecretManager:
		return openGoogle(ctx, name, profile, redactor)
	default:
		return openBao(ctx, name, profile, read, redactor)
	}
}

// heldSession is a session with the first profile that opened it.
type heldSession struct {
	session
	name    string
	profile Profile
}

// Broker connects the slots of one template with the profiles of the operator.
type Broker struct {
	slots    []Slot
	bindings map[string]string
	profiles map[string]Profile
	host     Host
	sops     *sopsTool
}

// New validates the bindings against the declared slots.
func New(slots []Slot, bindings map[string]string, profiles map[string]Profile, host Host) (*Broker, error) {
	declared := map[string]bool{}
	for _, slot := range slots {
		declared[slot.Name] = true
	}
	for _, name := range sortedNames(bindings) {
		if !declared[name] {
			return nil, fail(CodeContract, "the deployment binds the credential slot %q, which the template does not declare", name)
		}
	}
	if host.margin == 0 {
		host.margin = expiryMargin
	}
	return &Broker{slots: slots, bindings: bindings, profiles: profiles, host: host}, nil
}

func sortedNames(values map[string]string) []string {
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// Active reports whether the template declares slots. Otherwise the engines
// keep the environment of ainfra@v1.
func (broker *Broker) Active() bool { return len(broker.slots) > 0 }

func (broker *Broker) needed(phases []string) []Slot {
	var slots []Slot
	for _, slot := range broker.slots {
		if slices.ContainsFunc(phases, slot.in) {
			slots = append(slots, slot)
		}
	}
	return slots
}

// Require performs every check that needs no credential: bindings, profiles,
// and the executables of the sources.
func (broker *Broker) Require(ctx context.Context, phases []string) error {
	for _, slot := range broker.needed(phases) {
		name, bound := broker.bindings[slot.Name]
		if !bound {
			return fail(CodeContract, "the credential slot %q has no binding", slot.Name)
		}
		profile, known := broker.profiles[name]
		if !known {
			return fail(CodeProfile, "the credential profile %q of slot %q does not exist", name, slot.Name)
		}
		if profile.Provider == ProviderSOPS && broker.sops == nil {
			tool, err := findSOPS(ctx, broker.host.SOPSPath, broker.host.Parent)
			if err != nil {
				return err
			}
			broker.sops = tool
		}
	}
	return nil
}

// Check resolves authority and version of the slots of the phases without
// delivering a value. Everything it obtains is revoked before it returns.
func (broker *Broker) Check(ctx context.Context, phases, delivered []string) ([]Binding, error) {
	slots := slices.DeleteFunc(broker.needed(phases), func(slot Slot) bool {
		return slices.ContainsFunc(delivered, slot.in)
	})
	if len(slots) == 0 {
		return nil, nil
	}
	if err := broker.Require(ctx, phases); err != nil {
		return nil, err
	}
	set := &acquisitionSet{broker: broker}
	bindings, _, err := set.acquire(ctx, slots, false)
	return bindings, errors.Join(err, set.revoke(ctx))
}

// acquisitionSet owns the sessions of one acquisition.
type acquisitionSet struct {
	broker   *Broker
	sessions map[string]heldSession
}

func (set *acquisitionSet) acquire(ctx context.Context, slots []Slot, deliver bool) (
	[]Binding, map[string]string, error,
) {
	broker := set.broker
	bindings, values := make([]Binding, 0, len(slots)), map[string]string{}
	lifetimes := map[string]time.Duration{}
	for _, slot := range slots {
		profile := broker.profiles[broker.bindings[slot.Name]]
		key := sessionKey(profile)
		lifetimes[key] = max(lifetimes[key], profile.MinimumLifetime)
	}
	for _, slot := range slots {
		name := broker.bindings[slot.Name]
		profile := broker.profiles[name]
		found, err := set.source(ctx, name, profile, deliver, lifetimes[sessionKey(profile)])
		if err != nil {
			return nil, nil, fmt.Errorf("credential slot %q: %w", slot.Name, err)
		}
		if deliver || !profile.leased() {
			broker.host.redact(found.value)
			value, err := checkValue(found.value, slot.Delivery)
			if err != nil {
				return nil, nil, fmt.Errorf("credential slot %q: %w", slot.Name, acquisition(name, err))
			}
			broker.host.Redactor.Add(value)
			if deliver {
				values[slot.Name] = value
			}
		}
		authority, err := json.Marshal(found.authority)
		if err != nil {
			return nil, nil, err
		}
		bindings = append(bindings, Binding{Slot: slot.Name, Profile: name, Provider: profile.Provider,
			Engine: slot.Engine, Delivery: slot.Delivery, Authority: authority, Version: found.version})
	}
	return bindings, values, nil
}

// sessionKey groups profiles that must share one login, read, and lease.
func sessionKey(profile Profile) string {
	profile.Field, profile.MinimumLifetime = "", 0
	return fmt.Sprintf("%#v", profile)
}

func (set *acquisitionSet) source(ctx context.Context, name string, profile Profile,
	deliver bool, lifetime time.Duration,
) (source, error) {
	broker := set.broker
	switch profile.Provider {
	case ProviderEnvironment:
		value := lookupVariable(broker.host.Parent, profile.Variable)
		if value == "" {
			return source{}, acquisition(name, errors.New("the variable is not set or empty"))
		}
		return source{value: value, authority: map[string]any{
			"kind": "operator-managed", "variable": profile.Variable}}, nil
	case ProviderSOPS:
		return broker.sops.read(ctx, name, profile, broker.host.Parent)
	}
	key := sessionKey(profile)
	held, open := set.sessions[key]
	if !open {
		read := deliver || !profile.leased()
		opened, err := openSession(ctx, name, profile, read, broker.host.Redactor)
		held = heldSession{session: opened, name: name, profile: profile}
		if set.sessions == nil {
			set.sessions = map[string]heldSession{}
		}
		set.sessions[key] = held
		if err != nil {
			return source{}, err
		}
		if !profile.leased() {
			// The token has done its work. A token from a file stays valid.
			if err := held.close(context.WithoutCancel(ctx)); err != nil {
				return source{}, err
			}
		} else if read && held.remaining() < lifetime {
			_ = held.refresh(ctx)
			if held.remaining() < lifetime {
				return source{}, acquisition(name, errors.New("the credential does not live long enough"))
			}
		}
	}
	found, err := held.found(profile)
	if err != nil {
		return source{}, acquisition(name, err)
	}
	return found, nil
}

func (set *acquisitionSet) revoke(ctx context.Context) error {
	var failures []error
	for _, held := range set.sessions {
		failures = append(failures, held.close(context.WithoutCancel(ctx)))
	}
	set.sessions = nil
	return errors.Join(failures...)
}

func lookupVariable(environment []string, name string) string {
	for _, entry := range environment {
		if candidate, value, found := strings.Cut(entry, "="); found && candidate == name {
			return value
		}
	}
	return ""
}

// Lease holds the credentials of one lifecycle phase until Close.
type Lease struct {
	Bindings []Binding

	context     context.Context
	cancel      context.CancelFunc
	environment map[string]string
	set         *acquisitionSet
	files       *delivery
	monitor     sync.WaitGroup
	stop        context.CancelFunc
	margin      time.Duration
	mu          sync.Mutex
	lost        error
	closed      bool
}

// Acquire obtains and delivers the credentials of one phase. Without needed
// slots it returns an empty lease.
func (broker *Broker) Acquire(ctx context.Context, phase string) (*Lease, error) {
	lease := &Lease{context: ctx, environment: map[string]string{}, margin: broker.host.margin,
		cancel: func() {}, stop: func() {}}
	slots := broker.needed([]string{phase})
	if len(slots) == 0 {
		return lease, nil
	}
	if err := broker.Require(ctx, []string{phase}); err != nil {
		return nil, err
	}
	runtimeDirectory := lookupVariable(broker.host.Parent, "XDG_RUNTIME_DIR")
	if err := RemoveStaleDeliveries(runtimeDirectory, broker.host.RunsRoot); err != nil {
		return nil, err
	}
	lease.set = &acquisitionSet{broker: broker}
	bindings, values, err := lease.set.acquire(ctx, slots, true)
	if err == nil {
		lease.Bindings = bindings
		err = lease.deliver(slots, values, deliveryBases(runtimeDirectory, broker.host.RunsRoot),
			broker.host.DeploymentRoot)
	}
	if err != nil {
		return nil, errors.Join(err, lease.Close())
	}
	lease.context, lease.cancel = context.WithCancel(ctx)
	lease.watch(ctx)
	return lease, nil
}

func (lease *Lease) deliver(slots []Slot, values map[string]string, bases []string, deployment string) error {
	for _, slot := range slots {
		if slot.Delivery.File == "" {
			lease.environment[slot.Delivery.Environment] = values[slot.Name]
			continue
		}
		if lease.files == nil {
			files, err := newDelivery(bases, deployment)
			if err != nil {
				return fail(CodeAcquisition, "credential slot %q: %s", slot.Name, err)
			}
			lease.files = files
		}
		path, err := lease.files.write(slot.Name, values[slot.Name])
		if err != nil {
			return fail(CodeAcquisition, "credential slot %q: %s", slot.Name, err)
		}
		lease.environment[slot.Delivery.File] = path
	}
	return nil
}

// watch keeps every dynamic credential alive and cancels the phase when one is
// about to end.
func (lease *Lease) watch(ctx context.Context) {
	watched, stop := context.WithCancel(ctx)
	lease.stop = stop
	for _, held := range lease.set.sessions {
		if !held.profile.leased() {
			continue
		}
		lease.monitor.Go(func() { lease.keep(watched, held) })
	}
}

func (lease *Lease) keep(ctx context.Context, held heldSession) {
	for {
		remaining := held.remaining()
		wait := max(min(remaining*2/3, remaining-lease.margin), lease.margin/60)
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		// A server that hangs must not delay the interruption. The last lookup
		// starts at the margin and gets a short time of its own.
		limited, cancel := context.WithTimeout(ctx, max(held.remaining()-lease.margin, lease.margin/4))
		_ = held.refresh(limited)
		cancel()
		if ctx.Err() != nil {
			return
		}
		if held.remaining() <= lease.margin {
			lease.mu.Lock()
			lease.lost = fail(CodeLost,
				"credential profile %q: the credential was about to end while the engine ran", held.name)
			lease.mu.Unlock()
			lease.cancel()
			return
		}
	}
}

// Context is cancelled when a credential of the phase is about to end.
// Without a lease it is the given context.
func (lease *Lease) Context(fallback context.Context) context.Context {
	if lease == nil {
		return fallback
	}
	return lease.context
}

// Environment returns the variables for the child processes of the phase.
func (lease *Lease) Environment() map[string]string {
	if lease == nil {
		return nil
	}
	copied := make(map[string]string, len(lease.environment))
	for name, value := range lease.environment {
		copied[name] = value
	}
	return copied
}

// Lost returns the failure that interrupted the phase, or nil.
func (lease *Lease) Lost() error {
	if lease == nil {
		return nil
	}
	lease.mu.Lock()
	defer lease.mu.Unlock()
	return lease.lost
}

// Close removes delivered files and revokes what ainfra obtained. It is safe
// to call it more than once.
func (lease *Lease) Close() error {
	if lease == nil || lease.closed {
		return nil
	}
	lease.closed = true
	lease.stop()
	lease.monitor.Wait()
	lease.cancel()
	clear(lease.environment)
	failure := lease.files.remove()
	if lease.set != nil {
		failure = errors.Join(failure, lease.set.revoke(lease.context))
	}
	return failure
}

// Compare refuses a phase whose credentials differ from the reviewed plan.
func (broker *Broker) Compare(recorded *[]Binding, current []Binding) error {
	if !broker.Active() {
		return nil
	}
	if recorded == nil {
		return fail(CodeAuthority, "the reviewed plan does not record the credentials of the template")
	}
	for _, binding := range current {
		index := slices.IndexFunc(*recorded, func(candidate Binding) bool {
			return candidate.Slot == binding.Slot
		})
		if index < 0 {
			return fail(CodeAuthority, "the reviewed plan does not record the credential slot %q", binding.Slot)
		}
		reviewed := (*recorded)[index]
		if !sameAuthority(reviewed, binding) {
			return fail(CodeAuthority, "the authority of the credential slot %q differs from the reviewed plan", binding.Slot)
		}
		if reviewed.Version != binding.Version && !broker.mayRotate(binding) {
			return fail(CodeAuthority, "the version of the credential slot %q differs from the reviewed plan", binding.Slot)
		}
	}
	return nil
}

func sameAuthority(left, right Binding) bool {
	var leftAuthority, rightAuthority any
	if json.Unmarshal(left.Authority, &leftAuthority) != nil ||
		json.Unmarshal(right.Authority, &rightAuthority) != nil {
		return false
	}
	return left.Slot == right.Slot && left.Profile == right.Profile &&
		left.Provider == right.Provider && left.Engine == right.Engine &&
		left.Delivery == right.Delivery && reflect.DeepEqual(leftAuthority, rightAuthority)
}

// mayRotate reads the entity of the current binding; the recorded one is equal,
// because sameAuthority passed.
func (broker *Broker) mayRotate(binding Binding) bool {
	profile := broker.profiles[binding.Profile]
	if !profile.AllowRotation {
		return false
	}
	if profile.Provider == ProviderGoogleSecretManager {
		return true // The recorded subject and resource names are never empty.
	}
	var authority struct {
		EntityID string `json:"entityId"`
	}
	return json.Unmarshal(binding.Authority, &authority) == nil && authority.EntityID != ""
}

// Merge combines the bindings of several acquisitions of one plan. The same
// slot must not change between them.
func Merge(groups ...[]Binding) ([]Binding, error) {
	merged := []Binding{}
	for _, group := range groups {
		for _, binding := range group {
			index := slices.IndexFunc(merged, func(candidate Binding) bool { return candidate.Slot == binding.Slot })
			if index < 0 {
				merged = append(merged, binding)
				continue
			}
			if !sameAuthority(merged[index], binding) || merged[index].Version != binding.Version {
				return nil, fail(CodeAuthority, "the credential slot %q changed during planning", binding.Slot)
			}
		}
	}
	slices.SortFunc(merged, func(left, right Binding) int { return strings.Compare(left.Slot, right.Slot) })
	return merged, nil
}
