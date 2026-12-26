package plugbackup

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDownload(t *testing.T) {
	var page string
	plug := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, password, _ := r.BasicAuth()
		if user != "admin" || password != "right" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/dl" || r.Referer() != page+"/" {
			w.Write([]byte("<html>"))
			return
		}
		w.Header().Set("Content-Disposition", "attachment; filename=Config.dmp")
		w.Write([]byte("backup"))
	}))
	defer plug.Close()
	page = plug.URL

	file, err := New().download(t.Context(), page, "right")
	if err != nil || string(file) != "backup" {
		t.Fatalf("got %q, %v", file, err)
	}
	if _, err := New().download(t.Context(), page, "wrong"); !errors.Is(err, ErrPassword) {
		t.Fatalf("got %v", err)
	}
	if _, err := New().download(t.Context(), page+"/other", "right"); !errors.Is(err, ErrUnexpected) {
		t.Fatalf("got %v", err)
	}
}

func TestOnlyPrivateAddressesAreContacted(t *testing.T) {
	for _, ip := range []string{"", "8.8.8.8", "127.0.0.1", "169.254.169.254", "::1", "example.com", "192.168.1.2:81", "192.168.1.2/x"} {
		if _, err := New().Fetch(t.Context(), ip, "p"); !errors.Is(err, ErrUnreachable) {
			t.Fatalf("%q gave %v", ip, err)
		}
	}
}
