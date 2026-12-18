//go:build integration

// Package emulator starts the pinned AWS Emulator for integration tests
// (ADR 0012) and records what reaches it. It is imported only by tests
// built with the integration tag: test/integration and the allow-list's
// own emulator test in internal/aws.
package emulator

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
)

// The emulator gives each RDS instance an endpoint port from
// ListenerBase to ListenerBase+ListenerPorts-1, published from a
// container as the same ports on 127.0.0.1. A test creates at most a few
// instances.
const (
	ListenerBase  = 20000
	ListenerPorts = 5
)

// Emulator is a running AWS Emulator, pinned in tools/versions.env, with
// auth on and telemetry off, and its HOME in a temporary directory.
type Emulator struct {
	// Endpoint is its HTTPS endpoint on loopback.
	Endpoint string
	// CAFile is the CA that signed its certificate.
	CAFile string
	// CredentialsFile is a shared credentials file holding its generated
	// key pair as the default profile.
	CredentialsFile string
	// KeyID and secret are that key pair.
	KeyID, secret string
}

// Start starts the pinned emulator for one test, from aws-emulator on PATH
// (CI) if it is the pinned version, else the image make emulator-image
// builds, and stops it when the test ends. With neither, the test is
// skipped, unless EMULATOR_REQUIRED=1 (CI), when it fails.
func Start(t *testing.T) *Emulator {
	t.Helper()
	home := t.TempDir()
	var dataPort, hostPort string
	switch {
	case binaryIsPinned(t):
		dataPort = startBinary(t, home)
		hostPort = dataPort
	case lookPath("docker"):
		dataPort, hostPort = startContainer(t, home)
	default:
		unavailable(t, "neither the pinned aws-emulator nor docker is on PATH")
	}
	// The emulator writes its key pair and CA here, per data port.
	dir := filepath.Join(home, ".aws", "emulator", dataPort)
	e := &Emulator{
		Endpoint:        "https://127.0.0.1:" + hostPort,
		CAFile:          filepath.Join(dir, "ca.pem"),
		CredentialsFile: filepath.Join(dir, "emulator_credentials"),
	}
	return e.waitReady(t)
}

// binaryIsPinned reports whether aws-emulator on PATH is the version
// tools/versions.env pins; the ADR 0012 results hold only for that one.
func binaryIsPinned(t *testing.T) bool {
	t.Helper()
	if !lookPath("aws-emulator") {
		return false
	}
	out, err := exec.Command("aws-emulator", "--version").Output()
	if err != nil {
		t.Logf("aws-emulator --version: %v; trying Docker", err)
		return false
	}
	want := pinnedEmulatorVersion(t)
	for _, line := range strings.Split(string(out), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "Version:"); ok {
			if got := strings.TrimSpace(v); got != want {
				t.Logf("aws-emulator on PATH is %s, not the pinned %s; trying Docker", got, want)
				return false
			}
			return true
		}
	}
	t.Logf("aws-emulator --version printed no version; trying Docker")
	return false
}

func lookPath(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// unavailable skips the test, or fails it when CI requires the emulator.
func unavailable(t *testing.T, why string) {
	t.Helper()
	if os.Getenv("EMULATOR_REQUIRED") == "1" {
		t.Fatalf("AWS Emulator required but unavailable: %s", why)
	}
	t.Skipf("AWS Emulator unavailable (%s); run make emulator-image, or set EMULATOR_REQUIRED=1 to fail instead", why)
}

// startBinary runs a local aws-emulator on a free loopback port and
// returns that port.
func startBinary(t *testing.T, home string) string {
	t.Helper()
	port := strconv.Itoa(freePort(t))
	cmd := exec.Command("aws-emulator", "--telemetry", "off", "--auth", "on", "--bind", "127.0.0.1", "--port", port)
	cmd.Env = append(os.Environ(), "HOME="+home, "EMULATOR_LISTENER_PORT_RANGE="+listenerRange())
	var logs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &logs, &logs
	// Its own process group, so stopping it reaches the engines it starts
	// for instance endpoints; and Wait gives up on their copy of the
	// output pipe rather than block on it.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Start(); err != nil {
		t.Fatalf("start aws-emulator: %v", err)
	}
	t.Cleanup(func() {
		// SIGTERM first, so it closes its engine listeners and removes its
		// folder; kill the whole group only if it hangs.
		group := -cmd.Process.Pid
		done := make(chan struct{})
		go func() {
			_ = cmd.Wait() // a signalled process reports an error; it's ours to stop
			close(done)
		}()
		_ = syscall.Kill(group, syscall.SIGTERM) // if it already exited, Wait has returned
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			_ = syscall.Kill(group, syscall.SIGKILL) // it ignored SIGTERM; nothing more to do on failure
			<-done
		}
		_ = syscall.Kill(group, syscall.SIGKILL) // engines left behind in the group; usually none
		if t.Failed() {
			t.Logf("aws-emulator output:\n%s", logs.String())
		}
	})
	return port
}

// startContainer runs the pinned image with its data port published on a
// free loopback port. It returns the port inside the container, which
// names its folder under HOME, and the published one.
func startContainer(t *testing.T, home string) (dataPort, hostPort string) {
	t.Helper()
	image := "cwdi-aws-emulator:" + pinnedEmulatorVersion(t)
	if err := exec.Command("docker", "image", "inspect", image).Run(); err != nil {
		unavailable(t, "image "+image+" not built, or Docker not running")
	}
	out, err := exec.Command("docker", "run", "-d", "--rm",
		// As the host user, so its files in the mounted HOME are ours to
		// read and remove (Docker on Linux doesn't map ownership).
		"--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		"-e", "HOME=/emuhome", "-v", home+":/emuhome",
		"-e", "EMULATOR_LISTENER_PORT_RANGE="+listenerRange(),
		"-p", "127.0.0.1::9297", "-p", "127.0.0.1:"+listenerRange()+":"+listenerRange(),
		image, "--auth", "on").CombinedOutput()
	if err != nil {
		t.Fatalf("docker run %s: %v\n%s", image, err, out)
	}
	id := strings.TrimSpace(string(out))
	t.Cleanup(func() {
		if t.Failed() {
			logs, _ := exec.Command("docker", "logs", id).CombinedOutput() // best effort, for the failure message
			t.Logf("emulator logs:\n%s", logs)
		}
		_ = exec.Command("docker", "stop", id).Run() // --rm removes it; a failed stop only leaks a container
	})
	mapped, err := exec.Command("docker", "port", id, "9297/tcp").CombinedOutput()
	if err != nil {
		t.Fatalf("docker port: %v\n%s", err, mapped)
	}
	_, hostPort, err = net.SplitHostPort(strings.TrimSpace(strings.SplitN(string(mapped), "\n", 2)[0]))
	if err != nil {
		t.Fatalf("docker port output %q: %v", mapped, err)
	}
	return "9297", hostPort
}

func listenerRange() string {
	return fmt.Sprintf("%d-%d", ListenerBase, ListenerBase+ListenerPorts-1)
}

// pinnedEmulatorVersion reads AWS_EMULATOR_VERSION from tools/versions.env
// at the module root, wherever the test runs from.
func pinnedEmulatorVersion(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no go.mod above the test's directory")
		}
		dir = parent
	}
	f, err := os.Open(filepath.Join(dir, "tools", "versions.env"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		if v, ok := strings.CutPrefix(s.Text(), "AWS_EMULATOR_VERSION="); ok {
			return v
		}
	}
	t.Fatal("tools/versions.env has no AWS_EMULATOR_VERSION")
	return ""
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// waitReady waits for the emulator's files and health check, then reads
// its key pair.
func (e *Emulator) waitReady(t *testing.T) *Emulator {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for {
		if _, err := os.Stat(e.CredentialsFile); err == nil {
			if _, err := os.Stat(e.CAFile); err == nil {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("emulator wrote no credentials and CA within 60s (%s)", e.CredentialsFile)
		}
		time.Sleep(200 * time.Millisecond)
	}
	client := e.httpClient(t)
	for {
		resp, err := client.Get(e.Endpoint + "/__admin/health")
		if err == nil {
			_ = resp.Body.Close() // nothing to read
			if resp.StatusCode == http.StatusOK {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("emulator not healthy within 60s: %v", err)
		}
		time.Sleep(200 * time.Millisecond)
	}
	e.KeyID, e.secret = readKeyPair(t, e.CredentialsFile)
	return e
}

// readKeyPair reads the default profile's keys from a credentials file.
func readKeyPair(t *testing.T, path string) (id, secret string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(b), "\n") {
		k, v, _ := strings.Cut(line, "=")
		switch strings.TrimSpace(k) {
		case "aws_access_key_id":
			id = strings.TrimSpace(v)
		case "aws_secret_access_key":
			secret = strings.TrimSpace(v)
		}
	}
	if id == "" || secret == "" {
		t.Fatalf("%s holds no key pair", path)
	}
	return id, secret
}

// httpClient trusts the emulator's CA.
func (e *Emulator) httpClient(t *testing.T) *http.Client {
	t.Helper()
	pem, err := os.ReadFile(e.CAFile)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		t.Fatalf("%s holds no certificate", e.CAFile)
	}
	return &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}}
}

// SetupConfig is an SDK config for test setup (creating instances and
// roles), which cwdi itself can never do. It never reads the environment,
// and its endpoint is checked to be loopback (ADR 0009).
func (e *Emulator) SetupConfig(t *testing.T) awssdk.Config {
	t.Helper()
	requireLoopback(t, e.Endpoint)
	return awssdk.Config{
		Region:       "us-east-1",
		Credentials:  credentials.NewStaticCredentialsProvider(e.KeyID, e.secret, ""),
		BaseEndpoint: awssdk.String(e.Endpoint),
		HTTPClient:   e.httpClient(t),
	}
}

// UseFor points the AWS SDK's environment at endpoint, which must be
// loopback, with the emulator's keys and CA, isolated from the
// developer's own AWS setup. extraConfig is appended to the shared
// config file.
func (e *Emulator) UseFor(t *testing.T, endpoint, extraConfig string) {
	t.Helper()
	requireLoopback(t, endpoint)
	config := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(config, []byte("[default]\nregion = us-east-1\n"+extraConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{
		"AWS_CONFIG_FILE":             config,
		"AWS_SHARED_CREDENTIALS_FILE": e.CredentialsFile,
		"AWS_CA_BUNDLE":               e.CAFile,
		"AWS_ENDPOINT_URL":            endpoint,
		"AWS_REGION":                  "us-east-1",
		"AWS_EC2_METADATA_DISABLED":   "true",
	} {
		t.Setenv(k, v)
	}
	// Anything else that could pick credentials, an endpoint or a region.
	for _, k := range []string{
		"AWS_PROFILE", "AWS_DEFAULT_PROFILE", "AWS_DEFAULT_REGION", "AWS_SDK_LOAD_CONFIG",
		"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN",
		"AWS_ROLE_ARN", "AWS_ROLE_SESSION_NAME", "AWS_WEB_IDENTITY_TOKEN_FILE",
		"AWS_CONTAINER_CREDENTIALS_FULL_URI", "AWS_CONTAINER_CREDENTIALS_RELATIVE_URI", "AWS_CONTAINER_AUTHORIZATION_TOKEN",
		"AWS_IGNORE_CONFIGURED_ENDPOINT_URLS", "AWS_ENDPOINT_URL_STS", "AWS_ENDPOINT_URL_RDS", "AWS_ENDPOINT_URL_PI", "AWS_ENDPOINT_URL_EC2",
	} {
		t.Setenv(k, "")
	}
}

// requireLoopback fails the test unless endpoint's host is a loopback
// address: setup may mutate, so it must never reach real AWS.
func requireLoopback(t *testing.T, endpoint string) {
	t.Helper()
	u, err := url.Parse(endpoint)
	if err != nil {
		t.Fatalf("endpoint %q: %v", endpoint, err)
	}
	if ip := net.ParseIP(u.Hostname()); ip == nil || !ip.IsLoopback() {
		t.Fatalf("endpoint %q is not a loopback address; refusing to run", endpoint)
	}
}

// Call is one request a Recorder forwarded.
type Call struct {
	// Op is "Service Operation" for RPCv2 (PI) or the query Action (RDS,
	// STS), such as "DescribeDBInstances".
	Op string
	// KeyID is the access key the request was signed with.
	KeyID string
	// Token says whether it carried a session token.
	Token bool
	// Status is the emulator's response status.
	Status int
}

// Recorder is a plain-HTTP loopback proxy in front of the emulator that
// records each request, so tests can see what reached the wire and how it
// was signed.
type Recorder struct {
	// URL is the proxy's address, for AWS_ENDPOINT_URL.
	URL   string
	mu    sync.Mutex
	calls []Call
}

var credentialKey = regexp.MustCompile(`Credential=([A-Za-z0-9]+)/`)

// Recorder starts a Recorder in front of the emulator for one test.
func (e *Emulator) Recorder(t *testing.T) *Recorder {
	t.Helper()
	target, err := url.Parse(e.Endpoint)
	if err != nil {
		t.Fatal(err)
	}
	r := &Recorder{}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			// Keep the client's Host header: it is part of the SigV4
			// signature.
			pr.Out.Host = pr.In.Host
		},
		Transport: e.httpClient(t).Transport,
		// Record a call as soon as its response arrives, before its body
		// reaches the client: a test that reads Calls after its request
		// returns must see it.
		ModifyResponse: func(resp *http.Response) error {
			r.record(resp.Request.Context(), resp.StatusCode)
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, req *http.Request, err error) {
			r.record(req.Context(), http.StatusBadGateway)
			http.Error(w, err.Error(), http.StatusBadGateway)
		},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		c := &Call{Op: operationOf(req), Token: req.Header.Get("X-Amz-Security-Token") != ""}
		if m := credentialKey.FindStringSubmatch(req.Header.Get("Authorization")); m != nil {
			c.KeyID = m[1]
		}
		proxy.ServeHTTP(w, req.WithContext(context.WithValue(req.Context(), callKey{}, c)))
	}))
	t.Cleanup(srv.Close)
	r.URL = srv.URL
	return r
}

// callKey carries a request's Call from the handler to the proxy hooks.
type callKey struct{}

// record appends the Call in ctx with the emulator's status.
func (r *Recorder) record(ctx context.Context, status int) {
	c, ok := ctx.Value(callKey{}).(*Call)
	if !ok {
		return
	}
	c.Status = status
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, *c)
}

// operationOf names a request's operation: the RPCv2 path's last element,
// or the query form's Action.
func operationOf(req *http.Request) string {
	if i := strings.LastIndex(req.URL.Path, "/operation/"); i >= 0 {
		return req.URL.Path[i+len("/operation/"):]
	}
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return ""
	}
	req.Body = io.NopCloser(bytes.NewReader(body))
	form, err := url.ParseQuery(string(body))
	if err != nil {
		return ""
	}
	return form.Get("Action")
}

// Calls returns what the recorder has forwarded so far.
func (r *Recorder) Calls() []Call {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Call(nil), r.calls...)
}

// WaitFor polls cond every second until it returns nil or timeout passes,
// and returns cond's last error.
func WaitFor(ctx context.Context, timeout time.Duration, cond func(context.Context) error) error {
	deadline := time.Now().Add(timeout)
	for {
		err := cond(ctx)
		if err == nil || time.Now().After(deadline) {
			return err
		}
		select {
		case <-ctx.Done():
			return errors.Join(err, ctx.Err())
		case <-time.After(time.Second):
		}
	}
}
