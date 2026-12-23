package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/IBT-MERN-STACK/addis-eats-backend/internal/auth"
	"github.com/IBT-MERN-STACK/addis-eats-backend/internal/jobs"
	"github.com/IBT-MERN-STACK/addis-eats-backend/internal/menu"
	"github.com/IBT-MERN-STACK/addis-eats-backend/internal/notify"
	"github.com/IBT-MERN-STACK/addis-eats-backend/internal/order"
	"github.com/IBT-MERN-STACK/addis-eats-backend/internal/storage"
	"github.com/IBT-MERN-STACK/addis-eats-backend/internal/stream"
	"github.com/IBT-MERN-STACK/addis-eats-backend/internal/user"
)

type testClient struct {
	t       *testing.T
	handler http.Handler
	seq     atomic.Int64
}

func newTestApp(t *testing.T) *testClient {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	app := &application{
		config: config{
			env:            "development",
			origins:        []string{"http://localhost:3000"},
			uploadDir:      t.TempDir(),
			maxUploadBytes: 5 << 20,
		},
		logger:   logger,
		dishes:   menu.NewMemoryStore(),
		orders:   order.NewMemoryStore(),
		users:    user.NewMemoryStore(),
		tokens:   auth.NewTokenService("test-secret-0123456789"),
		limiter:  newRateLimiter(),
		files:    storage.NewLocalStore(t.TempDir()),
		notifier: notify.NewLogNotifier(logger),
		hub:      stream.NewHub(),
		tickets:  stream.NewTicketStore(),
		pool:     jobs.New(2, 32, logger),
	}
	t.Cleanup(func() { _ = app.pool.Shutdown(context.Background()) })
	return &testClient{t: t, handler: app.routes()}
}

func (tc *testClient) do(method, path, token string, body any) *httptest.ResponseRecorder {
	tc.t.Helper()
	var buf io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			tc.t.Fatalf("marshal body: %v", err)
		}
		buf = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, buf)
	// A unique remote address per call keeps the global rate limiter from
	// interfering with contract assertions.
	n := tc.seq.Add(1)
	req.RemoteAddr = fmt.Sprintf("10.1.%d.%d:12345", n/250, n%250+1)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rr := httptest.NewRecorder()
	tc.handler.ServeHTTP(rr, req)
	return rr
}

func (tc *testClient) login(phone, password string) string {
	tc.t.Helper()
	rr := tc.do("POST", "/v1/auth/login", "", map[string]string{"phone": phone, "password": password})
	if rr.Code != http.StatusOK {
		tc.t.Fatalf("login %s: got %d %s", phone, rr.Code, rr.Body.String())
	}
	var out struct {
		Data struct {
			AccessToken string `json:"access_token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
		tc.t.Fatalf("decode login: %v", err)
	}
	return out.Data.AccessToken
}

func TestContract(t *testing.T) {
	tc := newTestApp(t)
	customer := tc.login("0911223344", "Customer123!")
	courier := tc.login("0922334455", "Courier123!")
	restaurant := tc.login("0933445566", "Restaurant123!")

	t.Run("health envelope", func(t *testing.T) {
		rr := tc.do("GET", "/v1/health", "", nil)
		if rr.Code != 200 {
			t.Fatalf("got %d", rr.Code)
		}
		var env map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &env)
		if _, ok := env["data"]; !ok {
			t.Fatalf("missing data envelope: %s", rr.Body.String())
		}
	})

	t.Run("login rejects bad password", func(t *testing.T) {
		rr := tc.do("POST", "/v1/auth/login", "", map[string]string{"phone": "0911223344", "password": "wrong"})
		if rr.Code != 401 {
			t.Fatalf("got %d", rr.Code)
		}
	})

	t.Run("dishes list envelope and meta", func(t *testing.T) {
		rr := tc.do("GET", "/v1/dishes?limit=3", "", nil)
		if rr.Code != 200 {
			t.Fatalf("got %d", rr.Code)
		}
		var env struct {
			Data []map[string]any `json:"data"`
			Meta map[string]any   `json:"meta"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil || len(env.Data) != 3 || env.Meta["total"] == nil {
			t.Fatalf("bad list body: %s", rr.Body.String())
		}
	})

	t.Run("dish not found 404", func(t *testing.T) {
		rr := tc.do("GET", "/v1/dishes/d999", "", nil)
		if rr.Code != 404 {
			t.Fatalf("got %d", rr.Code)
		}
	})

	t.Run("create order requires auth", func(t *testing.T) {
		rr := tc.do("POST", "/v1/orders", "", map[string]any{"area": "Bole", "phone": "0911223344", "dish_ids": []string{"d1"}})
		if rr.Code != 401 {
			t.Fatalf("got %d", rr.Code)
		}
	})

	t.Run("courier forbidden from placing order", func(t *testing.T) {
		rr := tc.do("POST", "/v1/orders", courier, map[string]any{"area": "Bole", "phone": "0911223344", "dish_ids": []string{"d1"}})
		if rr.Code != 403 {
			t.Fatalf("got %d %s", rr.Code, rr.Body.String())
		}
	})

	t.Run("validation failure 422 with fields", func(t *testing.T) {
		rr := tc.do("POST", "/v1/orders", customer, map[string]any{"area": "Ayat", "phone": "123", "dish_ids": []string{"d1", "d1"}})
		if rr.Code != 422 {
			t.Fatalf("got %d %s", rr.Code, rr.Body.String())
		}
		var env struct {
			Error struct {
				Fields map[string]string `json:"fields"`
			} `json:"error"`
		}
		_ = json.Unmarshal(rr.Body.Bytes(), &env)
		if len(env.Error.Fields) == 0 {
			t.Fatalf("expected fields: %s", rr.Body.String())
		}
	})

	var orderID string
	t.Run("customer creates order 201 with Location", func(t *testing.T) {
		rr := tc.do("POST", "/v1/orders", customer, map[string]any{"area": "Bole", "phone": "+251911223344", "dish_ids": []string{"d1", "d2"}})
		if rr.Code != 201 || rr.Header().Get("Location") == "" {
			t.Fatalf("got %d loc=%q body=%s", rr.Code, rr.Header().Get("Location"), rr.Body.String())
		}
		var env struct {
			Data struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		_ = json.Unmarshal(rr.Body.Bytes(), &env)
		orderID = env.Data.ID
	})

	t.Run("cross-user order returns 404", func(t *testing.T) {
		// Token for a customer who does not own the order.
		other, err := auth.NewTokenService("test-secret-0123456789").GeneratePair(user.User{ID: "u-other", Role: user.RoleCustomer})
		if err != nil {
			t.Fatal(err)
		}
		rr := tc.do("GET", "/v1/orders/"+orderID, other.AccessToken, nil)
		if rr.Code != 404 {
			t.Fatalf("got %d %s", rr.Code, rr.Body.String())
		}
	})

	t.Run("illegal transition is 422 about state", func(t *testing.T) {
		rr := tc.do("PATCH", "/v1/orders/"+orderID, customer, map[string]string{"status": "delivered"})
		if rr.Code != 422 {
			t.Fatalf("got %d %s", rr.Code, rr.Body.String())
		}
	})

	t.Run("valid cancel transition 200", func(t *testing.T) {
		rr := tc.do("PATCH", "/v1/orders/"+orderID, customer, map[string]string{"status": "cancelled"})
		if rr.Code != 200 {
			t.Fatalf("got %d %s", rr.Code, rr.Body.String())
		}
	})

	t.Run("restaurant not owner cannot upload dish image", func(t *testing.T) {
		// The seeded dish belongs to u-9c5d; this restaurant token is for a different id.
		other, err := auth.NewTokenService("test-secret-0123456789").GeneratePair(user.User{ID: "u-other-rest", Role: user.RoleRestaurant})
		if err != nil {
			t.Fatal(err)
		}
		rr := tc.do("POST", "/v1/dishes/d1/image", other.AccessToken, nil)
		if rr.Code != 404 {
			t.Fatalf("got %d %s", rr.Code, rr.Body.String())
		}
	})

	t.Run("customer forbidden from image upload route", func(t *testing.T) {
		rr := tc.do("POST", "/v1/dishes/d1/image", customer, nil)
		if rr.Code != 403 {
			t.Fatalf("got %d %s", rr.Code, rr.Body.String())
		}
	})

	t.Run("stream ticket succeeds for authed user", func(t *testing.T) {
		rr := tc.do("POST", "/v1/stream/ticket", customer, nil)
		if rr.Code != 200 {
			t.Fatalf("got %d %s", rr.Code, rr.Body.String())
		}
	})

	t.Run("unknown route 404 envelope", func(t *testing.T) {
		rr := tc.do("GET", "/v1/does-not-exist", "", nil)
		if rr.Code != 404 {
			t.Fatalf("got %d", rr.Code)
		}
		var env map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &env)
		if _, ok := env["error"]; !ok {
			t.Fatalf("missing error envelope: %s", rr.Body.String())
		}
	})

	_ = restaurant
}
