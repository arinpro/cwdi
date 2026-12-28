package aws

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sync"
	"testing"
	"time"
)

// ec2Reply answers with an EC2 XML fixture.
func ec2Reply(t *testing.T, status int, name string) *http.Response {
	t.Helper()
	return reply(status, "text/xml", readFixture(t, "ec2/"+name))
}

func TestForClassAsksEC2WithoutTheDBPrefix(t *testing.T) {
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		return ec2Reply(t, http.StatusOK, "describe-instance-types.xml")
	}}
	n, err := newTestSession(t, rt).VCPUs().ForClass(context.Background(), "db.r6g.large")
	if err != nil || n != 2 {
		t.Fatalf("ForClass(db.r6g.large) = %d, %v; want 2, nil", n, err)
	}
	form, _ := url.ParseQuery(string(bodyOf(rt.reqs[0]))) // the fixture transport kept the body
	if got := form.Get("InstanceType.1"); got != "r6g.large" {
		t.Errorf("asked EC2 for %q, want r6g.large", got)
	}
}

func TestForClassCachesAnswersAndMisses(t *testing.T) {
	rt := &fixtureTransport{respond: func(_ string, req *http.Request) *http.Response {
		form, _ := url.ParseQuery(string(bodyOf(req)))
		if form.Get("InstanceType.1") == "r6g.large" {
			return ec2Reply(t, http.StatusOK, "describe-instance-types.xml")
		}
		return ec2Reply(t, http.StatusOK, "describe-instance-types-empty.xml")
	}}
	v := newTestSession(t, rt).VCPUs()
	for range 2 {
		for class, want := range map[string]int{"db.r6g.large": 2, "db.x9z.large": 0} {
			if n, err := v.ForClass(context.Background(), class); err != nil || n != want {
				t.Errorf("ForClass(%s) = %d, %v; want %d, nil", class, n, err, want)
			}
		}
	}
	if n := rt.count("DescribeInstanceTypes"); n != 2 {
		t.Errorf("DescribeInstanceTypes calls = %d, want 2: one per class, answer or miss (ADR 0010)", n)
	}
}

func TestForClassSkipsTPCClasses(t *testing.T) {
	rt := &fixtureTransport{}
	v := newTestSession(t, rt).VCPUs()
	for range 2 {
		if n, err := v.ForClass(context.Background(), "db.r5.4xlarge.tpc2.mem4x"); err != nil || n != 0 {
			t.Errorf("ForClass(.tpc class) = %d, %v; want 0, nil", n, err)
		}
	}
	if n := rt.count(""); n != 0 {
		t.Errorf("calls for a .tpc class = %d, want 0: EC2 has no such class", n)
	}
}

func TestForClassInvalidTypeIsAMiss(t *testing.T) {
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		return ec2Reply(t, http.StatusBadRequest, "error-invalid-instance-type.xml")
	}}
	v := newTestSession(t, rt).VCPUs()
	for range 2 {
		if n, err := v.ForClass(context.Background(), "db.x2iedn.metal"); err != nil || n != 0 {
			t.Errorf("ForClass(unknown to EC2) = %d, %v; want 0, nil", n, err)
		}
	}
	if n := rt.count("DescribeInstanceTypes"); n != 1 {
		t.Errorf("DescribeInstanceTypes calls = %d, want 1: a miss is cached", n)
	}
}

func TestForClassDenialNamesTheActionAndIsNotCached(t *testing.T) {
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		return ec2Reply(t, http.StatusForbidden, "error-unauthorized.xml")
	}}
	v := newTestSession(t, rt).VCPUs()
	for range 2 {
		_, err := v.ForClass(context.Background(), "db.r6g.large")
		awsErr, ok := errors.AsType[*Error](err)
		if !ok || awsErr.Kind != KindDenied || awsErr.Action != "ec2:DescribeInstanceTypes" {
			t.Fatalf("ForClass() error = %v, want a denial naming ec2:DescribeInstanceTypes (AC22)", err)
		}
	}
	if n := rt.count("DescribeInstanceTypes"); n != 2 {
		t.Errorf("DescribeInstanceTypes calls = %d, want 2: a denial is retried once granted", n)
	}
}

func TestForClassShortDenialStillNamesTheAction(t *testing.T) {
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		return ec2Reply(t, http.StatusForbidden, "error-unauthorized-short.xml")
	}}
	_, err := newTestSession(t, rt).VCPUs().ForClass(context.Background(), "db.r6g.large")
	if awsErr, ok := errors.AsType[*Error](err); !ok || awsErr.Action != "ec2:DescribeInstanceTypes" {
		t.Fatalf("ForClass() error = %v, want a denial naming ec2:DescribeInstanceTypes: it's the only action the call needs (AC22)", err)
	}
}

func TestForClassWithoutADBClassMakesNoCall(t *testing.T) {
	rt := &fixtureTransport{}
	v := newTestSession(t, rt).VCPUs()
	for _, class := range []string{"", "r6g.large", "db."} {
		if n, err := v.ForClass(context.Background(), class); err != nil || n != 0 {
			t.Errorf("ForClass(%q) = %d, %v; want 0, nil", class, n, err)
		}
	}
	if n := rt.count(""); n != 0 {
		t.Errorf("calls = %d, want 0: EC2 would list every type for an empty one", n)
	}
}

func TestForClassConcurrentLookupsShareOneCall(t *testing.T) {
	release := make(chan struct{})
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		<-release
		return ec2Reply(t, http.StatusOK, "describe-instance-types.xml")
	}}
	s := newTestSession(t, rt)
	v := s.VCPUs()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if n, err := v.ForClass(context.Background(), "db.r6g.large"); err != nil || n != 2 {
				t.Errorf("ForClass() = %d, %v; want 2, nil", n, err)
			}
		})
	}
	waitUntil(t, func() bool { return s.vcpus.waitingFor() == 7 }) // one asks, seven wait
	close(release)
	wg.Wait()
	if n := rt.count("DescribeInstanceTypes"); n != 1 {
		t.Errorf("DescribeInstanceTypes calls = %d for 8 concurrent lookups of one class, want 1", n)
	}
}

func TestForClassWaiterGivesUpWithItsContext(t *testing.T) {
	release := make(chan struct{})
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		<-release
		return ec2Reply(t, http.StatusOK, "describe-instance-types.xml")
	}}
	v := newTestSession(t, rt).VCPUs()
	held := make(chan struct{})
	go func() { // holds the lookup until the test ends
		defer close(held)
		_, _ = v.ForClass(context.Background(), "db.r6g.large")
	}()
	defer func() { // let the holder finish, and wait for it: nothing outlives the test
		close(release)
		<-held
	}()
	waitUntil(t, func() bool { return rt.count("") > 0 })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := v.ForClass(ctx, "db.r6g.large"); !errors.Is(err, context.Canceled) {
		t.Errorf("waiting ForClass() with a cancelled context = %v, want context.Canceled", err)
	}
}

func TestForClassWaiterRetriesAfterAFailedLookup(t *testing.T) {
	release := make(chan struct{})
	var mu sync.Mutex
	asked := 0
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		mu.Lock()
		asked++
		first := asked <= maxAttempts
		mu.Unlock()
		if first { // every attempt of the first lookup fails, once released
			<-release
			return reply(http.StatusInternalServerError, "text/xml", nil)
		}
		return ec2Reply(t, http.StatusOK, "describe-instance-types.xml")
	}}
	s := newTestSession(t, rt)
	v := s.VCPUs()
	failed := make(chan error, 1)
	go func() { _, err := v.ForClass(context.Background(), "db.r6g.large"); failed <- err }()
	waitUntil(t, func() bool { return rt.count("") > 0 })
	waited := make(chan int, 1)
	go func() { n, _ := v.ForClass(context.Background(), "db.r6g.large"); waited <- n }()
	waitUntil(t, func() bool { return s.vcpus.waitingFor() == 1 })
	close(release)
	if err := <-failed; err == nil {
		t.Error("the first lookup succeeded; want it to fail")
	}
	if n := <-waited; n != 2 {
		t.Errorf("the waiting lookup = %d, want 2: it retries after the first fails", n)
	}
}

func TestForClassSkipsServerless(t *testing.T) {
	rt := &fixtureTransport{}
	if n, err := newTestSession(t, rt).VCPUs().ForClass(context.Background(), "db.serverless"); err != nil || n != 0 {
		t.Errorf("ForClass(db.serverless) = %d, %v; want 0, nil", n, err)
	}
	if n := rt.count(""); n != 0 {
		t.Errorf("calls = %d, want 0: serverless is always unknown (AC8)", n)
	}
}

// waitUntil polls cond until it holds, failing the test after 5s.
func waitUntil(t *testing.T, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !cond(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("condition not met within 5s")
		}
	}
}

func TestForClassOtherErrorsAreNotCached(t *testing.T) {
	calls := 0
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		calls++
		if calls <= maxAttempts { // the first ForClass: every attempt fails
			return reply(http.StatusInternalServerError, "text/xml", nil)
		}
		return ec2Reply(t, http.StatusOK, "describe-instance-types.xml")
	}}
	v := newTestSession(t, rt).VCPUs()
	if _, err := v.ForClass(context.Background(), "db.r6g.large"); err == nil {
		t.Fatal("ForClass() error = nil on a server error")
	}
	if n, err := v.ForClass(context.Background(), "db.r6g.large"); err != nil || n != 2 {
		t.Errorf("ForClass() after a failure = %d, %v; want 2, nil", n, err)
	}
}

func TestKnownVCPUs(t *testing.T) {
	for _, tc := range []struct {
		name    string
		in      Instance
		n       int
		askLoad bool
	}{
		{"customised Oracle class", Instance{Class: "db.r5.4xlarge.tpc2.mem4x", ProcessorVCPUs: 4}, 4, false},
		{"Enhanced Monitoring on", Instance{Class: "db.r6g.large", MonitoringInterval: 60}, 0, true},
		{"Enhanced Monitoring off asks the load too (ADR 0019)", Instance{Class: "db.r6g.large"}, 0, true},
		{"ProcessorFeatures win over the load metric", Instance{ProcessorVCPUs: 8, MonitoringInterval: 60}, 8, false},
		{"serverless is never known", Instance{Class: "db.serverless", MonitoringInterval: 60, ProcessorVCPUs: 4}, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if n, ask := tc.in.KnownVCPUs(); n != tc.n || ask != tc.askLoad {
				t.Errorf("KnownVCPUs() = %d, %v; want %d, %v", n, ask, tc.n, tc.askLoad)
			}
		})
	}
}

func TestServerless(t *testing.T) {
	if !(Instance{Class: "db.serverless"}).Serverless() || (Instance{Class: "db.r6g.large"}).Serverless() {
		t.Error("Serverless() must be true for db.serverless only")
	}
}
