// Package aws is cwdi's only door to AWS. It resolves the region and
// credentials through the SDK's default chain, builds clients that can make
// only the read operations on an explicit allow-list (ADR 0009), and returns
// cwdi's own types and errors, so no other package imports the AWS SDK.
package aws

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/pi"
	"github.com/aws/aws-sdk-go-v2/service/rds"
)

// maxAttempts caps each call at three attempts with the SDK's jittered
// backoff (spec F1).
const maxAttempts = 3

// callTimeout bounds each call, retries included (spec F2).
const callTimeout = 15 * time.Second

// opListInstances is the listing operation; AC22 names it when a denied
// listing carries no action.
const opListInstances = "rds:DescribeDBInstances"

// ErrNoRegion means no region came from --region, the environment or the
// profile. The CLI maps it to exit code 2 (spec AC1).
var ErrNoRegion = errors.New("no AWS region: set --region or AWS_REGION")

// Settings are the CLI's choices. Zero values mean "use the SDK default
// chain".
type Settings struct {
	// Profile names a shared-config profile (--profile).
	Profile string
	// Region overrides the region from the environment and profile
	// (--region).
	Region string
}

// Session holds a loaded AWS configuration and the clients built from it.
// The concrete clients never leave this package (ADR 0009).
type Session struct {
	cfg     awssdk.Config
	profile string
	timeout time.Duration
	rds     *rds.Client
	pi      *pi.Client
	ec2     *ec2.Client
	vcpus   classCache
	// stats is what this session knows of each instance's statistics,
	// by resource id (R1b FB2).
	stats statsGate
}

// statsVerdict is what TopSQL does about an instance's statistics.
type statsVerdict int

const (
	// statsUnknown: the first call asks, and may retry without them.
	statsUnknown statsVerdict = iota
	// statsAsk: ask for them, with no retry.
	statsAsk
	// statsRefused: Performance Insights refused them; don't ask.
	statsRefused
)

// statsGate holds each instance's statsVerdict and, while it's unknown,
// the one call finding out, so concurrent calls can't each retry (FB2: at
// most one extra call per instance per session). It follows classCache's
// pattern.
type statsGate struct {
	mu      sync.Mutex
	verdict map[string]statsVerdict
	pending map[string]chan struct{} // closed when that call ends
	waiting int                      // calls waiting on another's
}

// waitingFor reports how many calls are waiting on another's, so tests
// can tell when concurrent calls have queued.
func (g *statsGate) waitingFor() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.waiting
}

// claim returns the instance's verdict. While it's unknown it lets one
// caller find out (owner true; that caller must call decide) and makes
// the rest wait for that one; a waiter gives up with ctx.
func (g *statsGate) claim(ctx context.Context, instance string) (v statsVerdict, owner bool, err error) {
	for {
		g.mu.Lock()
		if v := g.verdict[instance]; v != statsUnknown {
			g.mu.Unlock()
			return v, false, nil
		}
		wait, busy := g.pending[instance]
		if !busy {
			if g.pending == nil {
				g.pending = map[string]chan struct{}{}
			}
			g.pending[instance] = make(chan struct{})
			g.mu.Unlock()
			return statsUnknown, true, nil
		}
		g.waiting++
		g.mu.Unlock()
		select {
		case <-wait: // decided, or still unknown and free to try
		case <-ctx.Done():
		}
		g.mu.Lock()
		g.waiting--
		g.mu.Unlock()
		if ctx.Err() != nil {
			return statsUnknown, false, ctx.Err()
		}
	}
}

// decide records the owner's verdict for the instance, ends its call and
// wakes the waiters.
func (g *statsGate) decide(instance string, v statsVerdict) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.verdict == nil {
		g.verdict = map[string]statsVerdict{}
	}
	g.verdict[instance] = v
	close(g.pending[instance])
	delete(g.pending, instance)
}

// Open loads the AWS configuration for s. It reads only the environment
// and shared config files: no network call happens until a client is used.
// It returns ErrNoRegion when no region resolves.
func Open(ctx context.Context, s Settings) (*Session, error) {
	var opts []func(*config.LoadOptions) error
	if s.Profile != "" {
		opts = append(opts, config.WithSharedConfigProfile(s.Profile))
	}
	if s.Region != "" {
		opts = append(opts, config.WithRegion(s.Region))
	}
	cfg, err := config.LoadDefaultConfig(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("load AWS config: %w", err)
	}
	if cfg.Region == "" {
		return nil, ErrNoRegion
	}
	return newSession(cfg, resolvedProfile(s.Profile, cfg)), nil
}

// resolvedProfile names the shared-config profile the SDK loaded: flag,
// else AWS_PROFILE, else AWS_DEFAULT_PROFILE (the SDK's own order), else
// "" for the default chain.
// The UI shows it, so it must match the credentials actually used.
func resolvedProfile(flag string, cfg awssdk.Config) string {
	if flag != "" {
		return flag
	}
	for _, src := range cfg.ConfigSources {
		if env, ok := src.(config.EnvConfig); ok && env.SharedConfigProfile != "" {
			return env.SharedConfigProfile
		}
	}
	return ""
}

// newSession builds the allow-listed clients for cfg. The allow-list goes
// on each service client, never on cfg itself, so the credential
// providers' own STS and SSO clients are untouched (ADR 0009).
func newSession(cfg awssdk.Config, profile string) *Session {
	return &Session{
		cfg:     cfg,
		profile: profile,
		timeout: callTimeout,
		rds: rds.NewFromConfig(cfg, func(o *rds.Options) {
			o.RetryMaxAttempts = maxAttempts
			o.APIOptions = append(o.APIOptions, addAllowList)
		}),
		pi: pi.NewFromConfig(cfg, func(o *pi.Options) {
			o.RetryMaxAttempts = maxAttempts
			o.APIOptions = append(o.APIOptions, addAllowList)
		}),
		ec2: ec2.NewFromConfig(cfg, func(o *ec2.Options) {
			o.RetryMaxAttempts = maxAttempts
			o.APIOptions = append(o.APIOptions, addAllowList)
		}),
		vcpus: classCache{counts: map[string]int{}, pending: map[string]chan struct{}{}},
	}
}

// Region is the region the session uses.
func (s *Session) Region() string { return s.cfg.Region }

// Profile is the shared-config profile in use: from --profile, else from
// AWS_PROFILE or AWS_DEFAULT_PROFILE, else "" for the default chain.
func (s *Session) Profile() string { return s.profile }

// do runs one AWS call for op under the per-call timeout and returns its
// error classified.
func (s *Session) do(ctx context.Context, op string, call func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	return classify(op, call(ctx))
}

// Endpoint reports where requests go when that isn't AWS's own endpoint:
// the override from AWS_ENDPOINT_URL, a service-specific variable or the
// profile, so the UI can show it (spec AC24). It returns "" for AWS's own
// endpoints, and lists each distinct override when RDS, Performance
// Insights and EC2 differ: every client that signs a request is checked.
func (s *Session) Endpoint() string {
	var out []string
	for _, e := range []*string{s.rds.Options().BaseEndpoint, s.pi.Options().BaseEndpoint, s.ec2.Options().BaseEndpoint} {
		if v := awssdk.ToString(e); v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return strings.Join(out, ", ")
}
