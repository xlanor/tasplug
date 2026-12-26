package plugbackup

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"time"
)

const (
	username  = "admin"
	maxBackup = 64 << 10
	timeout   = 15 * time.Second
)

var (
	ErrUnreachable = errors.New("the server could not reach the plug's web page")
	ErrPassword    = errors.New("the plug did not accept that password")
	ErrUnexpected  = errors.New("the plug did not return a backup")
)

type Client struct {
	http *http.Client
}

func New() *Client {
	return &Client{http: &http.Client{
		Timeout:       timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (c *Client) Fetch(ctx context.Context, ip, password string) ([]byte, error) {
	address, err := netip.ParseAddr(ip)
	if err != nil || !address.Is4() || !address.IsPrivate() {
		return nil, ErrUnreachable
	}
	return c.download(ctx, "http://"+address.String(), password)
}

func (c *Client) download(ctx context.Context, page, password string) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, page+"/dl", nil)
	if err != nil {
		return nil, err
	}
	request.SetBasicAuth(username, password)
	request.Header.Set("Referer", page+"/")
	response, err := c.http.Do(request)
	if err != nil {
		slog.Warn("fetch plug backup", "error", err)
		return nil, ErrUnreachable
	}
	defer response.Body.Close()
	switch {
	case response.StatusCode == http.StatusUnauthorized:
		return nil, ErrPassword
	case response.StatusCode != http.StatusOK, response.Header.Get("Content-Disposition") == "":
		return nil, ErrUnexpected
	}
	file, err := io.ReadAll(io.LimitReader(response.Body, maxBackup+1))
	if err != nil || len(file) == 0 || len(file) > maxBackup {
		return nil, ErrUnexpected
	}
	return file, nil
}
