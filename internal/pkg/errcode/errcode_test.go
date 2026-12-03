package errcode

import (
	"errors"
	"net/http"
	"testing"
)

func TestErrorWrapAndAs(t *testing.T) {
	t.Parallel()
	root := errors.New("dial timeout")
	err := Unavailable("rpc down", root)
	if !errors.Is(err, root) {
		t.Fatal("unwrap broken")
	}
	got, ok := As(err)
	if !ok || got.Code != CodeUnavailable {
		t.Fatalf("As failed: %#v", got)
	}
	if HTTPStatus(err) != http.StatusServiceUnavailable {
		t.Fatal("http status")
	}
	if HTTPStatus(errors.New("x")) != http.StatusInternalServerError {
		t.Fatal("default status")
	}
}

func TestConstructors(t *testing.T) {
	t.Parallel()
	cases := []struct {
		err  *Error
		code Code
		http int
	}{
		{InvalidArgument("bad"), CodeInvalidArgument, http.StatusBadRequest},
		{NotFound("gone"), CodeNotFound, http.StatusNotFound},
		{Conflict("dup"), CodeConflict, http.StatusConflict},
		{RateLimited("slow"), CodeRateLimited, http.StatusTooManyRequests},
		{ReorgDetected("fork"), CodeReorgDetected, http.StatusConflict},
		{Internal("boom", nil), CodeInternal, http.StatusInternalServerError},
		{RPCFailover("switch", nil), CodeRPCFailover, http.StatusBadGateway},
		{FailedPrecondition("lock"), CodeFailedPrecond, http.StatusPreconditionFailed},
	}
	for _, tc := range cases {
		if tc.err.Code != tc.code || tc.err.HTTP != tc.http {
			t.Fatalf("%s: got %s/%d", tc.code, tc.err.Code, tc.err.HTTP)
		}
		if tc.err.Error() == "" {
			t.Fatal("empty error string")
		}
	}
}
