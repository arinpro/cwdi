// Package aws is cwdi's only door to AWS. It resolves the region and
// credentials through the SDK's default chain, builds clients that can make
// only the read operations on an explicit allow-list (ADR 0009), and returns
// cwdi's own types and errors, so no other package imports the AWS SDK.
package aws

import (
	"context"
	"errors"
	"fmt"
	"time"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
)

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
	// Now is the clock that ends every query window (spec F13). Nil means
	// time.Now.
	Now func() time.Time
}

// Session holds a loaded AWS configuration and the clients built from it.
type Session struct {
	cfg     awssdk.Config
	profile string
	now     func() time.Time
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
	now := s.Now
	if now == nil {
		now = time.Now
	}
	return &Session{cfg: cfg, profile: s.Profile, now: now}, nil
}

// Region is the region the session uses.
func (s *Session) Region() string { return s.cfg.Region }

// Profile is the shared-config profile named with --profile, or "" for the
// default chain.
func (s *Session) Profile() string { return s.profile }
