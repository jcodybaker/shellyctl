package discovery

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jcodybaker/go-shelly"
)

// authServer mimics a password-protected Shelly: it challenges for digest auth and accepts
// any request which includes an Authorization header.
func authServer(t *testing.T) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), `Digest username="admin"`) {
			w.Header().Set("WWW-Authenticate",
				`Digest qop="auth", realm="shellyplus2pm-aabbccddeeff", nonce="1", algorithm=SHA-256`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(s.Close)
	return s
}

func TestAuthRequiredWithoutCallback(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	d := &Device{uri: authServer(t).URL + "/rpc", notifications: &notifications{}}
	c, err := d.Open(ctx)
	if err != nil {
		t.Fatalf("opening device: %v", err)
	}
	defer c.Disconnect(ctx)
	// Previously this panicked with a nil pointer dereference.
	_, _, err = (&shelly.ShellyGetStatusRequest{}).Do(ctx, c, d.AuthCallback(ctx))
	if err == nil || !strings.Contains(err.Error(), ErrAuthRequired.Error()) {
		t.Fatalf("expected %q, got %v", ErrAuthRequired, err)
	}
}

func TestAuthCallback(t *testing.T) {
	ctx := context.Background()
	if _, _, err := (&Device{}).AuthCallback(ctx)(); !errors.Is(err, ErrAuthRequired) {
		t.Fatalf("expected ErrAuthRequired, got %v", err)
	}
	var calls int
	d := &Device{authCallback: func(context.Context, string) (string, error) {
		calls++
		return "pw", nil
	}}
	// The password must survive being saved by the first call; long-running commands
	// authenticate repeatedly, and concurrently.
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			user, pw, err := d.AuthCallback(ctx)()
			if err != nil || user != shelly.DefaultAuthenticationUsername || pw != "pw" {
				t.Errorf("unexpected credentials %q %q %v", user, pw, err)
			}
		}()
	}
	wg.Wait()
	if calls != 1 {
		t.Errorf("expected the callback to be called once, got %d", calls)
	}
}
