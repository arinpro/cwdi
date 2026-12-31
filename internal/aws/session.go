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
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch"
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

// opClusters is the operation that reads cluster members' roles.
const opClusters = "rds:DescribeDBClusters"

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
	cw      *cloudwatch.Client
	vcpus   classCache
	// noStats holds the instances, by resource id, whose statistics
	// Performance Insights refused this session (R1b FB2).
	noStats instanceSet
	// noVCPUCounter holds the instances, by resource id, whose load call
	// AWS rejected while it asked for os.general.numVCPUs; answeredSlices
	// holds each slice an instance's load call has answered for, by
	// resource id and slice. T26's retry needs both (R3 spec).
	noVCPUCounter, answeredSlices instanceSet
	// cwDenied holds the instances, by identifier, whose CloudWatch
	// metrics AWS denied this session; eventsDenied holds the event
	// sources, by eventSource.key, whose events it denied (R3 spec T13).
	cwDenied, eventsDenied instanceSet
	// dims caches each instance's groups from AWS (spec D16).
	dims dimsCache
	// counters caches each instance's counter list, by resource id, and
	// counterListDenied holds those whose list AWS denied (R3 spec T9);
	// rejectedBatches holds the requests, by counterJob.key, that AWS
	// refused as naming an unknown counter (T21).
	counters                           counterCache
	counterListDenied, rejectedBatches instanceSet
}

// instanceSet is a set of keys, such as resource ids, safe for
// concurrent use.
type instanceSet struct {
	mu  sync.Mutex
	ids map[string]bool
}

func (s *instanceSet) has(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ids[id]
}

func (s *instanceSet) add(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ids == nil {
		s.ids = map[string]bool{}
	}
	s.ids[id] = true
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
		cw: cloudwatch.NewFromConfig(cfg, func(o *cloudwatch.Options) {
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
// Insights, EC2 and CloudWatch differ: every client that signs a request
// is checked.
func (s *Session) Endpoint() string {
	var out []string
	for _, e := range []*string{s.rds.Options().BaseEndpoint, s.pi.Options().BaseEndpoint, s.ec2.Options().BaseEndpoint, s.cw.Options().BaseEndpoint} {
		if v := awssdk.ToString(e); v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return strings.Join(out, ", ")
}
