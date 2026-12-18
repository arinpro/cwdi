//go:build integration

package integration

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
	"testing"
	"time"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
)

// The emulator's resource endpoints (one port per RDS instance) come from
// this range. Only the first few are published from a container, which
// is enough for the instances a test connects to; the rest still bind
// inside it, so creating hundreds of instances works.
const (
	listenerBase      = 20000
	listenerCount     = 300
	listenerPublished = 5
)

// emulator is a running AWS Emulator, pinned in tools/versions.env, with
// auth on and telemetry off, and its HOME in a temporary directory.
type emulator struct {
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

// startEmulator starts the emulator for one test, from aws-emulator on
// PATH (CI) or the image make emulator-image builds. With neither, the
// test is skipped, unless EMULATOR_REQUIRED=1 (CI), when it fails.
func startEmulator(t *testing.T) *emulator {
	t.Helper()
	home := t.TempDir()
	var dataPort, hostPort string
	switch {
	case lookPath("aws-emulator"):
		dataPort = startBinary(t, home)
		hostPort = dataPort
	case lookPath("docker"):
		dataPort, hostPort = startContainer(t, home)
	default:
		unavailable(t, "neither aws-emulator nor docker is on PATH")
	}
	// The emulator writes its key pair and CA here, per data port.
	dir := filepath.Join(home, ".aws", "emulator", dataPort)
	e := &emulator{
		Endpoint:        "https://127.0.0.1:" + hostPort,
		CAFile:          filepath.Join(dir, "ca.pem"),
		CredentialsFile: filepath.Join(dir, "emulator_credentials"),
	}
	return e.waitReady(t)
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
	cmd.Env = append(os.Environ(), "HOME="+home,
		fmt.Sprintf("EMULATOR_LISTENER_PORT_RANGE=%d-%d", listenerBase, listenerBase+listenerCount-1))
	var logs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &logs, &logs
	if err := cmd.Start(); err != nil {
		t.Fatalf("start aws-emulator: %v", err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill() // the process is ours; Wait below reaps it
		_ = cmd.Wait()         // a killed process always reports an error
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
	published := fmt.Sprintf("127.0.0.1:%d-%d:%d-%d", listenerBase, listenerBase+listenerPublished-1, listenerBase, listenerBase+listenerPublished-1)
	out, err := exec.Command("docker", "run", "-d", "--rm",
		"-e", "HOME=/emuhome", "-v", home+":/emuhome",
		"-e", fmt.Sprintf("EMULATOR_LISTENER_PORT_RANGE=%d-%d", listenerBase, listenerBase+listenerCount-1),
		"-p", "127.0.0.1::9297", "-p", published, image, "--auth", "on").CombinedOutput()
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
	mapped, err := exec.Command("docker", "port", id, "9297/tcp").Output()
	if err != nil {
		t.Fatalf("docker port: %v", err)
	}
	_, hostPort, err = net.SplitHostPort(strings.TrimSpace(strings.SplitN(string(mapped), "\n", 2)[0]))
	if err != nil {
		t.Fatalf("docker port output %q: %v", mapped, err)
	}
	return "9297", hostPort
}

// pinnedEmulatorVersion reads AWS_EMULATOR_VERSION from tools/versions.env.
func pinnedEmulatorVersion(t *testing.T) string {
	t.Helper()
	f, err := os.Open("../../tools/versions.env")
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
func (e *emulator) waitReady(t *testing.T) *emulator {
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
func (e *emulator) httpClient(t *testing.T) *http.Client {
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

// setupConfig is an SDK config for test setup (creating instances and
// roles), which cwdi itself can never do (ADR 0009).
func (e *emulator) setupConfig(t *testing.T) awssdk.Config {
	t.Helper()
	return awssdk.Config{
		Region:       "us-east-1",
		Credentials:  credentials.NewStaticCredentialsProvider(e.KeyID, e.secret, ""),
		BaseEndpoint: awssdk.String(e.Endpoint),
		HTTPClient:   e.httpClient(t),
	}
}

// useFor points the AWS SDK's environment at endpoint with the emulator's
// keys and CA, isolated from the developer's own AWS setup. extraConfig
// is appended to the shared config file.
func (e *emulator) useFor(t *testing.T, endpoint, extraConfig string) {
	t.Helper()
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
	for _, k := range []string{"AWS_PROFILE", "AWS_DEFAULT_PROFILE", "AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN", "AWS_ENDPOINT_URL_STS", "AWS_ENDPOINT_URL_RDS", "AWS_ENDPOINT_URL_PI"} {
		t.Setenv(k, "")
	}
}

// call is one request a recorder forwarded.
type call struct {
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

// recorder is a plain-HTTP loopback proxy in front of the emulator that
// records each request, so tests can see what reached the wire and how it
// was signed.
type recorder struct {
	URL   string
	mu    sync.Mutex
	calls []call
}

var credentialKey = regexp.MustCompile(`Credential=([A-Za-z0-9]+)/`)

func (e *emulator) recorder(t *testing.T) *recorder {
	t.Helper()
	target, err := url.Parse(e.Endpoint)
	if err != nil {
		t.Fatal(err)
	}
	r := &recorder{}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			// Keep the client's Host header: it is part of the SigV4
			// signature.
			pr.Out.Host = pr.In.Host
		},
		Transport: e.httpClient(t).Transport,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		c := call{Op: operationOf(req), Token: req.Header.Get("X-Amz-Security-Token") != ""}
		if m := credentialKey.FindStringSubmatch(req.Header.Get("Authorization")); m != nil {
			c.KeyID = m[1]
		}
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		proxy.ServeHTTP(sw, req)
		c.Status = sw.status
		r.mu.Lock()
		r.calls = append(r.calls, c)
		r.mu.Unlock()
	}))
	t.Cleanup(srv.Close)
	r.URL = srv.URL
	return r
}

// statusWriter remembers the status a handler wrote.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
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
func (r *recorder) Calls() []call {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]call(nil), r.calls...)
}

// waitFor polls cond every second until it returns nil or timeout passes.
func waitFor(ctx context.Context, timeout time.Duration, cond func(context.Context) error) error {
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
