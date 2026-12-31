package aws

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// isolate points the SDK at empty config files and clears the AWS
// environment, so the developer's own AWS setup can't leak into a test.
// It returns the path of the config file, for tests that add profiles.
func isolate(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config")
	creds := filepath.Join(dir, "credentials")
	for _, f := range []string{cfg, creds} {
		if err := os.WriteFile(f, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("AWS_CONFIG_FILE", cfg)
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", creds)
	for _, k := range []string{
		"AWS_REGION", "AWS_DEFAULT_REGION", "AWS_PROFILE", "AWS_DEFAULT_PROFILE",
		"AWS_ENDPOINT_URL", "AWS_ENDPOINT_URL_RDS", "AWS_ENDPOINT_URL_PI", "AWS_ENDPOINT_URL_EC2",
		"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN",
	} {
		t.Setenv(k, "")
	}
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	return cfg
}

func writeConfig(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestOpenResolvesRegionFromFlagThenEnvThenProfile(t *testing.T) {
	tests := []struct {
		name    string
		flag    string
		env     string
		profile string
		want    string
	}{
		{name: "flag beats env and profile", flag: "eu-west-1", env: "us-east-1", profile: "p", want: "eu-west-1"},
		{name: "env beats profile", env: "us-east-1", profile: "p", want: "us-east-1"},
		{name: "profile region when nothing else", profile: "p", want: "ap-south-1"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := isolate(t)
			writeConfig(t, cfg, "[profile p]\nregion = ap-south-1\n")
			t.Setenv("AWS_REGION", tc.env)
			s, err := Open(context.Background(), Settings{Profile: tc.profile, Region: tc.flag})
			if err != nil {
				t.Fatalf("Open() error = %v", err)
			}
			if got := s.Region(); got != tc.want {
				t.Errorf("Region() = %q, want %q", got, tc.want)
			}
			if got := s.Profile(); got != tc.profile {
				t.Errorf("Profile() = %q, want %q", got, tc.profile)
			}
		})
	}
}

func TestOpenWithNoRegionReturnsErrNoRegion(t *testing.T) {
	isolate(t)
	_, err := Open(context.Background(), Settings{})
	if !errors.Is(err, ErrNoRegion) {
		t.Fatalf("Open() error = %v, want ErrNoRegion", err)
	}
	if got, want := err.Error(), "no AWS region: set --region or AWS_REGION"; got != want {
		t.Errorf("error = %q, want %q", got, want)
	}
}

func TestOpenWithUnknownProfileIsAnError(t *testing.T) {
	isolate(t)
	_, err := Open(context.Background(), Settings{Profile: "missing", Region: "us-east-1"})
	if err == nil {
		t.Fatal("Open() with an unknown profile succeeded, want an error")
	}
}

func TestEndpointReportsOverrideOnlyWhenSet(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want string
	}{
		{name: "AWS's own endpoints", want: ""},
		{name: "one override for every service", env: map[string]string{"AWS_ENDPOINT_URL": "https://127.0.0.1:9297"}, want: "https://127.0.0.1:9297"},
		{name: "an override for one service", env: map[string]string{"AWS_ENDPOINT_URL_PI": "https://pi.example.test"}, want: "https://pi.example.test"},
		{name: "an override for EC2 only", env: map[string]string{"AWS_ENDPOINT_URL_EC2": "https://ec2.example.test"}, want: "https://ec2.example.test"},
		{name: "an override for CloudWatch only", env: map[string]string{"AWS_ENDPOINT_URL_CLOUDWATCH": "https://cw.example.test"}, want: "https://cw.example.test"},
		{
			name: "different overrides per service",
			env:  map[string]string{"AWS_ENDPOINT_URL_RDS": "https://rds.example.test", "AWS_ENDPOINT_URL_PI": "https://pi.example.test"},
			want: "https://rds.example.test, https://pi.example.test",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			isolate(t)
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			s, err := Open(context.Background(), Settings{Region: "us-east-1"})
			if err != nil {
				t.Fatalf("Open() error = %v", err)
			}
			if got := s.Endpoint(); got != tc.want {
				t.Errorf("Endpoint() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestProfileNamesTheProfileTheSDKUses(t *testing.T) {
	tests := []struct {
		name, flag, envProfile, envDefault, want string
	}{
		{name: "flag", flag: "p", want: "p"},
		{name: "AWS_PROFILE", envProfile: "p", want: "p"},
		{name: "AWS_DEFAULT_PROFILE", envDefault: "p", want: "p"},
		{name: "flag beats AWS_PROFILE", flag: "p", envProfile: "q", want: "p"},
		{name: "AWS_PROFILE beats AWS_DEFAULT_PROFILE", envProfile: "p", envDefault: "q", want: "p"},
		{name: "none is the default chain", want: ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := isolate(t)
			writeConfig(t, cfg, "[profile p]\nregion = ap-south-1\n[profile q]\nregion = ap-south-1\n")
			t.Setenv("AWS_PROFILE", tc.envProfile)
			t.Setenv("AWS_DEFAULT_PROFILE", tc.envDefault)
			s, err := Open(context.Background(), Settings{Profile: tc.flag, Region: "eu-west-1"})
			if err != nil {
				t.Fatalf("Open() error = %v", err)
			}
			if got := s.Profile(); got != tc.want {
				t.Errorf("Profile() = %q, want %q", got, tc.want)
			}
		})
	}
}
