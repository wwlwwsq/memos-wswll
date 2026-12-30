package api

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/types/known/emptypb"
)

func TestMetadataInterceptorForwardsSecurityHeaders(t *testing.T) {
	interceptor := NewMetadataInterceptor()
	req := connect.NewRequest(&emptypb.Empty{})
	req.Header().Set("Origin", "https://memos.example")
	req.Header().Set("X-Forwarded-Proto", "https")
	req.Header().Set("Forwarded", "for=203.0.113.1;proto=https")

	handler := interceptor.WrapUnary(func(ctx context.Context, _ connect.AnyRequest) (connect.AnyResponse, error) {
		md, ok := metadata.FromIncomingContext(ctx)
		if !ok {
			t.Fatal("expected metadata in context")
		}
		if got := md.Get("origin"); len(got) != 1 || got[0] != "https://memos.example" {
			t.Fatalf("unexpected origin metadata: %v", got)
		}
		if got := md.Get("x-forwarded-proto"); len(got) != 1 || got[0] != "https" {
			t.Fatalf("unexpected x-forwarded-proto metadata: %v", got)
		}
		if got := md.Get("forwarded"); len(got) != 1 || got[0] != "for=203.0.113.1;proto=https" {
			t.Fatalf("unexpected forwarded metadata: %v", got)
		}
		return connect.NewResponse(&emptypb.Empty{}), nil
	})

	response, err := handler(context.Background(), req)
	if err != nil {
		t.Fatalf("metadata interceptor returned error: %v", err)
	}
	if got := response.Header().Get("Cache-Control"); got != "no-cache, no-store, must-revalidate" {
		t.Fatalf("unexpected Cache-Control header: %q", got)
	}
	if got := response.Header().Get("Pragma"); got != "no-cache" {
		t.Fatalf("unexpected Pragma header: %q", got)
	}
	if got := response.Header().Get("Expires"); got != "0" {
		t.Fatalf("unexpected Expires header: %q", got)
	}
}

func TestMetadataInterceptorForwardsMultipleCookieHeaders(t *testing.T) {
	interceptor := NewMetadataInterceptor()
	req := connect.NewRequest(&emptypb.Empty{})
	req.Header().Add("Cookie", "theme=dark")
	req.Header().Add("Cookie", "memos_refresh=token-123")

	handler := interceptor.WrapUnary(func(ctx context.Context, _ connect.AnyRequest) (connect.AnyResponse, error) {
		md, ok := metadata.FromIncomingContext(ctx)
		if !ok {
			t.Fatal("expected metadata in context")
		}
		got := md.Get("cookie")
		if len(got) != 2 || got[0] != "theme=dark" || got[1] != "memos_refresh=token-123" {
			t.Fatalf("unexpected cookie metadata: %v", got)
		}
		return connect.NewResponse(&emptypb.Empty{}), nil
	})

	if _, err := handler(context.Background(), req); err != nil {
		t.Fatalf("metadata interceptor returned error: %v", err)
	}
}

func TestNewAuthorizationConnectErrorMapsFailureClass(t *testing.T) {
	unauthenticated := newAuthorizationConnectError(ErrUnauthenticated)
	if got := unauthenticated.Code(); got != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated error code = %v, want %v", got, connect.CodeUnauthenticated)
	}

	internal := newAuthorizationConnectError(errors.New("database unavailable"))
	if got := internal.Code(); got != connect.CodeInternal {
		t.Fatalf("internal error code = %v, want %v", got, connect.CodeInternal)
	}
	if got := internal.Message(); got != "failed to resolve API access policy" {
		t.Fatalf("internal error message = %q", got)
	}
}

// fakeStreamingHandlerConn is the minimal StreamingHandlerConn an interceptor
// test needs: a procedure name and request and response headers.
type fakeStreamingHandlerConn struct {
	connect.StreamingHandlerConn
	procedure string
	request   http.Header
	response  http.Header
}

func (c *fakeStreamingHandlerConn) Spec() connect.Spec {
	return connect.Spec{Procedure: c.procedure}
}

func (c *fakeStreamingHandlerConn) RequestHeader() http.Header {
	return c.request
}

func (c *fakeStreamingHandlerConn) ResponseHeader() http.Header {
	return c.response
}

func newFakeStreamingHandlerConn(procedure string) *fakeStreamingHandlerConn {
	return &fakeStreamingHandlerConn{
		procedure: procedure,
		request:   http.Header{},
		response:  http.Header{},
	}
}

func TestAuthInterceptorRefusesAnonymousStreamingCall(t *testing.T) {
	interceptor := NewAuthInterceptor(NewAuthorizer(nil, "test-secret"))
	called := false
	handler := interceptor.WrapStreamingHandler(func(context.Context, connect.StreamingHandlerConn) error {
		called = true
		return nil
	})
	err := handler(context.Background(), newFakeStreamingHandlerConn("/memos.api.AskService/AskMemos"))
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	require.False(t, called, "the streaming handler must not run for a protected method without credentials")
}

func TestMetadataInterceptorForwardsStreamingHeaders(t *testing.T) {
	interceptor := NewMetadataInterceptor()
	conn := newFakeStreamingHandlerConn("/memos.api.AskService/AskMemos")
	conn.request.Set("Origin", "https://memos.example")
	conn.request.Set("Authorization", "Bearer token")
	var got metadata.MD
	handler := interceptor.WrapStreamingHandler(func(ctx context.Context, _ connect.StreamingHandlerConn) error {
		md, ok := metadata.FromIncomingContext(ctx)
		if !ok {
			t.Fatal("expected metadata in context")
		}
		got = md
		return nil
	})
	require.NoError(t, handler(context.Background(), conn))
	require.Equal(t, []string{"https://memos.example"}, got.Get("origin"))
	require.Empty(t, got.Get("authorization"), "credentials stay out of metadata")
	require.Equal(t, "no-cache, no-store, must-revalidate", conn.response.Get("Cache-Control"))
}

func TestRecoveryInterceptorRecoversStreamingPanic(t *testing.T) {
	interceptor := NewRecoveryInterceptor(false)
	handler := interceptor.WrapStreamingHandler(func(context.Context, connect.StreamingHandlerConn) error {
		panic("boom")
	})
	err := handler(context.Background(), newFakeStreamingHandlerConn("/memos.api.AskService/AskMemos"))
	require.Equal(t, connect.CodeInternal, connect.CodeOf(err))
}
