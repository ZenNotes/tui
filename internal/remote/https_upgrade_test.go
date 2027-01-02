package remote_test

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ZenNotes/tui/internal/gatewaytest"
	"github.com/ZenNotes/tui/internal/remote"
)

const (
	plainAddress  = "http://notes.example.com"
	secureAddress = "https://notes.example.com"
)

func client(address string) (*remote.Client, *[]string) {
	c := remote.NewClient(address, gatewaytest.Token)
	c.Headers = []remote.Header{{Name: gatewaytest.Header, Value: "id"}}
	moves := &[]string{}
	c.OnMoved = func(from, to string) { *moves = append(*moves, from+" > "+to) }
	return c, moves
}

func wantSeen(t *testing.T, g *gatewaytest.Gateway, want ...string) {
	t.Helper()
	if got := g.Take(); !reflect.DeepEqual(got, append([]string(nil), want...)) {
		t.Errorf("the gateway saw %q, want %q", got, want)
	}
}

func TestServerThatRedirectsIsAskedOnceWithoutSecrets(t *testing.T) {
	g := gatewaytest.Start(t)
	c, moves := client(plainAddress)
	for range 2 {
		if _, err := c.GetCurrentVault(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	wantSeen(t, g, "http /api/capabilities", "https /api/vault +secrets", "https /api/vault +secrets")
	if c.Address() != secureAddress || !reflect.DeepEqual(*moves, []string{plainAddress + " > " + secureAddress}) {
		t.Errorf("address %q, moves %q", c.Address(), *moves)
	}
}

func TestSchemelessPublicNameNeverTouchesHTTP(t *testing.T) {
	g := gatewaytest.Start(t)
	c, moves := client("notes.example.com")
	if _, err := c.GetCurrentVault(context.Background()); err != nil {
		t.Fatal(err)
	}
	wantSeen(t, g, "https /api/vault +secrets")
	if len(*moves) != 0 {
		t.Errorf("nothing moved: %q", *moves)
	}
}

func TestServerWithOnlyHTTPStaysThere(t *testing.T) {
	g := gatewaytest.Start(t)
	g.AnswerHTTP()
	c, moves := client(plainAddress)
	if _, err := c.GetCurrentVault(context.Background()); err != nil {
		t.Fatal(err)
	}
	wantSeen(t, g, "http /api/capabilities", "http /api/vault +secrets")
	if c.Address() != plainAddress || len(*moves) != 0 {
		t.Errorf("address %q, moves %q", c.Address(), *moves)
	}
	// It starts to redirect while this client is open: the one request that
	// finds out is the last one over http.
	g.SendTo(func(r *http.Request) string { return "https://" + r.Host + r.URL.RequestURI() })
	for range 2 {
		if _, err := c.GetCurrentVault(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	wantSeen(t, g, "http /api/vault +secrets", "https /api/vault +secrets", "https /api/vault +secrets")
	if c.Address() != secureAddress || len(*moves) != 1 {
		t.Errorf("address %q, moves %q", c.Address(), *moves)
	}
}

func TestHTTPAddressWithItsOwnPortIsNotAsked(t *testing.T) {
	g := gatewaytest.Start(t)
	g.AnswerHTTP()
	c, _ := client(plainAddress + ":7878")
	if _, err := c.GetCurrentVault(context.Background()); err != nil {
		t.Fatal(err)
	}
	wantSeen(t, g, "http /api/vault +secrets")
}

func TestRedirectElsewhereIsNoMove(t *testing.T) {
	g := gatewaytest.Start(t)
	g.SendTo(func(r *http.Request) string {
		if r.URL.Path == "/api/capabilities" {
			return "https://login.example.com/"
		}
		return ""
	})
	c, moves := client(plainAddress)
	if _, err := c.GetCurrentVault(context.Background()); err != nil {
		t.Fatal(err)
	}
	if c.Address() != plainAddress || len(*moves) != 0 {
		t.Errorf("address %q, moves %q", c.Address(), *moves)
	}
}

func TestHTTPSThatDoesNotAnswerIsNeverTriedOverHTTP(t *testing.T) {
	for _, tc := range []struct {
		name, address, want string
		setUp               func(*gatewaytest.Gateway)
	}{
		{"typed without a scheme, port closed", "notes.example.com", "enter the address with http:// in front", (*gatewaytest.Gateway).CloseHTTPS},
		{"typed without a scheme, plain http there", "notes.example.com", "it does not speak https there. If it only has http, enter the address with http:// in front.", (*gatewaytest.Gateway).PlainHTTPS},
		{"redirected, port closed", plainAddress, "Could not connect to the ZenNotes server at " + secureAddress, (*gatewaytest.Gateway).CloseHTTPS},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := gatewaytest.Start(t)
			tc.setUp(g)
			c, moves := client(tc.address)
			for range 2 {
				_, err := c.GetCurrentVault(context.Background())
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("error %v", err)
				}
				// The callers phrase a failure again; it must not nest.
				if said := remote.ConnectionErrorMessage(tc.address, err); said != err.Error() {
					t.Errorf("phrased twice: %s", said)
				}
			}
			if leaked := gatewaytest.Leaked(g.Take()); leaked != nil {
				t.Errorf("sent over http: %q", leaked)
			}
			if len(*moves) != 0 {
				t.Errorf("kept an address that never answered: %q", *moves)
			}
		})
	}
}

func TestAddressIsNotKeptForARejectedToken(t *testing.T) {
	g := gatewaytest.Start(t)
	c, moves := client(plainAddress)
	c.AuthToken = "stale"
	if _, err := c.GetCurrentVault(context.Background()); remote.StatusOf(err) != http.StatusUnauthorized {
		t.Fatalf("error %v", err)
	}
	wantSeen(t, g, "http /api/capabilities", "https /api/vault +secrets")
	if len(*moves) != 0 {
		t.Errorf("moves %q", *moves)
	}
}

func TestChangeFeedGoesOverHTTPSOnly(t *testing.T) {
	g := gatewaytest.Start(t)
	c, _ := client(plainAddress)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	events, err := c.WatchChanges(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if ev := <-events; ev.Path != "A.md" {
		t.Errorf("event %+v", ev)
	}
	wantSeen(t, g, "http /api/capabilities", "https /api/watch +secrets")
}

func TestOneQuestionForManyRequestsAtOnce(t *testing.T) {
	g := gatewaytest.Start(t)
	c, moves := client(plainAddress)
	var wait sync.WaitGroup
	for range 8 {
		wait.Go(func() {
			if _, err := c.GetCurrentVault(context.Background()); err != nil {
				t.Error(err)
			}
		})
	}
	wait.Wait()
	asked := 0
	for _, s := range g.Take() {
		if strings.HasPrefix(s, "http ") {
			asked++
		}
	}
	if asked != 1 || len(*moves) != 1 {
		t.Errorf("%d requests over http and %d moves, want one of each", asked, len(*moves))
	}
}

// A server at https that sends a request down to http would get the token
// there in the clear, since net/http keeps it for the same host.
func TestRedirectDownToHTTPIsNotFollowed(t *testing.T) {
	g := gatewaytest.Start(t)
	g.AnswerHTTP()
	g.SendHTTPSTo(func(r *http.Request) string { return "http://" + r.Host + r.URL.RequestURI() })
	c, _ := client(secureAddress)
	if _, err := c.GetCurrentVault(context.Background()); err == nil || !strings.Contains(err.Error(), "sent the request on to "+plainAddress+". The token") {
		t.Errorf("error %v", err)
	}
	if _, err := c.WatchChanges(context.Background()); err == nil {
		t.Error("the change feed followed it")
	}
	wantSeen(t, g, "https /api/vault +secrets", "https /api/watch +secrets")
}

// Callers used to wait for one another: a server that takes connections but
// never answers held each of them for its full time limit, one by one.
func TestHangingServerHoldsNobodyBeyondTheirOwnLimit(t *testing.T) {
	g := gatewaytest.Start(t)
	g.HangHTTP(t)
	c, _ := client(plainAddress)
	patient, give := context.WithCancel(context.Background())
	first := make(chan error, 1)
	go func() {
		_, err := c.GetCurrentVault(patient)
		first <- err
	}()
	started := time.Now()
	var wait sync.WaitGroup
	for range 4 {
		wait.Go(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
			defer cancel()
			if _, err := c.GetCurrentVault(ctx); !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("error %v", err)
			}
		})
	}
	wait.Wait()
	if took := time.Since(started); took > 5*time.Second {
		t.Errorf("four callers with a 200 ms limit took %s", took)
	}
	select {
	case err := <-first:
		t.Errorf("the others gave up for the first one too: %v", err)
	default:
	}
	give()
	if err := <-first; !errors.Is(err, context.Canceled) {
		t.Errorf("error %v", err)
	}
	wantSeen(t, g, "http /api/capabilities")
}

func TestWaitingCallersShareAFailedQuestion(t *testing.T) {
	g := gatewaytest.Start(t)
	refuse := g.HoldHTTP()
	c, _ := client(plainAddress)
	failed := make(chan error, 4)
	for range cap(failed) {
		go func() {
			_, err := c.GetCurrentVault(context.Background())
			failed <- err
		}()
	}
	time.Sleep(200 * time.Millisecond) // let all of them wait
	refuse()
	for range cap(failed) {
		if err := <-failed; err == nil || !strings.Contains(err.Error(), "Could not connect to the ZenNotes server at "+plainAddress) {
			t.Errorf("error %v", err)
		}
	}
	wantSeen(t, g, "http /api/capabilities")
	// The next request asks again.
	g.AnswerHTTP()
	if _, err := c.GetCurrentVault(context.Background()); err != nil {
		t.Error(err)
	}
}

func TestTheFirstQuestionLeavesOutACredentialInTheAddress(t *testing.T) {
	g := gatewaytest.Start(t)
	sent := make(chan string, 4)
	g.SendTo(func(r *http.Request) string {
		sent <- r.Header.Get("Authorization")
		return "https://" + r.Host + r.URL.RequestURI()
	})
	if got, err := remote.SecureServerAddress(context.Background(), "http://user:word@notes.example.com"); err != nil || got != "https://user:word@notes.example.com" {
		t.Errorf("%q %v", got, err)
	}
	if len(sent) != 1 || <-sent != "" {
		t.Error("the question carried a credential over http")
	}
}
