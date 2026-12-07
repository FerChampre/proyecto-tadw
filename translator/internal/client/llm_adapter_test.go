package client

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestClientTranslateSuccessAndErrors(t *testing.T) {
	t.Run("200 OK", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/translate" || r.Method != http.MethodPost {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"items":[{"id":"1","text":"Hola","error":null}]}`))
		}))
		defer srv.Close()

		c := NewLLMAdapterClient(srv.URL, time.Second)
		res, err := c.Translate(context.Background(), "es", []TranslateItem{{ID: "1", Text: "Hello"}})
		if err != nil {
			t.Fatal(err)
		}
		if len(res) != 1 || res[0].Text == nil || *res[0].Text != "Hola" {
			t.Fatalf("res=%+v", res)
		}
	})

	t.Run("503 -> ErrUnavailable", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
		}))
		defer srv.Close()

		c := NewLLMAdapterClient(srv.URL, time.Second)
		_, err := c.Translate(context.Background(), "es", []TranslateItem{{ID: "1", Text: "Hello"}})
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("got %v, want ErrUnavailable", err)
		}
	})

	t.Run("timeout -> ErrUnavailable", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			time.Sleep(80 * time.Millisecond)
			w.WriteHeader(http.StatusOK)
		}))
		defer srv.Close()

		c := NewLLMAdapterClient(srv.URL, 20*time.Millisecond)
		_, err := c.Translate(context.Background(), "es", []TranslateItem{{ID: "1", Text: "Hello"}})
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("got %v, want ErrUnavailable", err)
		}
	})

	t.Run("500 internal_error -> ErrConfig", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":{"code":"internal_error"}}`))
		}))
		defer srv.Close()

		c := NewLLMAdapterClient(srv.URL, time.Second)
		_, err := c.Translate(context.Background(), "es", []TranslateItem{{ID: "1", Text: "Hello"}})
		if !errors.Is(err, ErrConfig) {
			t.Fatalf("got %v, want ErrConfig", err)
		}
	})

	t.Run("400 -> ErrConfig", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
		}))
		defer srv.Close()

		c := NewLLMAdapterClient(srv.URL, time.Second)
		_, err := c.Translate(context.Background(), "es", []TranslateItem{{ID: "1", Text: "Hello"}})
		if !errors.Is(err, ErrConfig) {
			t.Fatalf("got %v, want ErrConfig", err)
		}
	})
}
