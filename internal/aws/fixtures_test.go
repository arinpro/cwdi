package aws

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/aws/smithy-go/encoding/cbor"
)

// Fixtures live in testdata. Every one is hand-built from the AWS API
// reference; none is captured from a real account (ADR 0012).
//
// RDS speaks awsquery, so its fixtures are the XML bodies AWS sends.
// Performance Insights speaks RPCv2 CBOR in this SDK. CBOR isn't
// reviewable in a diff, so PI fixtures are JSON, and piReply encodes them.
// In PI JSON, a timestamp is written {"$time": "<RFC 3339>"}.

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// rdsReply answers with an RDS XML body.
func rdsReply(status int, body []byte) *http.Response {
	return reply(status, "text/xml", body)
}

// piReply answers with a PI fixture, decoded from JSON and encoded as CBOR.
func piReply(t *testing.T, status int, jsonBody []byte) *http.Response {
	t.Helper()
	var v any
	if err := json.Unmarshal(jsonBody, &v); err != nil {
		t.Fatalf("PI fixture is not JSON: %v", err)
	}
	val, err := toCBOR(v)
	if err != nil {
		t.Fatalf("PI fixture: %v", err)
	}
	r := reply(status, "application/cbor", cbor.Encode(val))
	r.Header.Set("Smithy-Protocol", "rpc-v2-cbor")
	return r
}

// piError answers with a PI error of the given type and message, in the
// shape the PI model defines: __type plus the Message member.
func piError(t *testing.T, status int, typ, msg string) *http.Response {
	t.Helper()
	return piErrorNS(t, status, "com.amazonaws.pi#"+typ, msg)
}

// piErrorNS answers with an RPCv2 CBOR error whose __type is the full
// shape id, such as "com.amazonaws.cloudwatch#AccessDenied".
func piErrorNS(t *testing.T, status int, typ, msg string) *http.Response {
	t.Helper()
	b, err := json.Marshal(map[string]string{"__type": typ, "Message": msg})
	if err != nil {
		t.Fatal(err)
	}
	return piReply(t, status, b)
}

func toCBOR(v any) (cbor.Value, error) {
	switch v := v.(type) {
	case nil:
		return &cbor.Nil{}, nil
	case bool:
		return cbor.Bool(v), nil
	case string:
		return cbor.String(v), nil
	case float64:
		if v == float64(int64(v)) && v >= 0 {
			return cbor.Uint(uint64(v)), nil
		}
		return cbor.Float64(v), nil
	case []any:
		l := make(cbor.List, 0, len(v))
		for _, e := range v {
			c, err := toCBOR(e)
			if err != nil {
				return nil, err
			}
			l = append(l, c)
		}
		return l, nil
	case map[string]any:
		if ts, ok := v["$time"].(string); ok && len(v) == 1 {
			tm, err := time.Parse(time.RFC3339, ts)
			if err != nil {
				return nil, err
			}
			return &cbor.Tag{ID: 1, Value: cbor.Float64(float64(tm.UnixMilli()) / 1000)}, nil
		}
		m := make(cbor.Map, len(v))
		for k, e := range v {
			c, err := toCBOR(e)
			if err != nil {
				return nil, err
			}
			m[k] = c
		}
		return m, nil
	default:
		return nil, fmt.Errorf("unsupported JSON value %T", v)
	}
}
