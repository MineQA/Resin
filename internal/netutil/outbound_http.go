package netutil

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Resinat/Resin/internal/node"
	"github.com/sagernet/sing-box/adapter"
	M "github.com/sagernet/sing/common/metadata"
)

const defaultOutboundUserAgent = "Resin/1.0"

type ConnLifecycleOp uint8

const (
	ConnLifecycleOpen ConnLifecycleOp = iota
	ConnLifecycleClose
)

// OutboundHTTPOptions controls outbound-backed HTTP execution behavior.
type OutboundHTTPOptions struct {
	// RequireStatusOK enforces HTTP 200 status; otherwise any status is accepted.
	RequireStatusOK bool
	// UserAgent overrides the request User-Agent when non-empty.
	UserAgent string
	// OnConnLifecycle is called with open/close lifecycle events to track connection
	// lifecycle for metrics. Set by probe callers to count outbound connections;
	// left nil for download callers (GeoIP, subscription) to exclude from stats.
	OnConnLifecycle func(op ConnLifecycleOp)
	// CheckRedirect is an optional redirect-URL validation callback. When non-nil,
	// it is called before following each redirect. The callback may reject redirects
	// to unsafe or malformed URLs by returning a non-nil error.
	// When nil, the default http.Client redirect policy applies (up to 10 redirects).
	// This is used by quality checks (ResponseFetcher) to enforce URL-shape safety;
	// legacy egress/latency probes leave this nil for backward compatibility.
	CheckRedirect func(req *http.Request, via []*http.Request) error
}

// OutboundHTTPResult holds the full response metadata from an outbound HTTP GET.
// Header is cloned before the original response is closed; the caller owns all
// fields and may read Body safely. Relay retains the actual connection's relay
// identity on both success and failure.
type OutboundHTTPResult struct {
	Body       []byte
	Latency    time.Duration
	StatusCode int
	Header     http.Header
	FinalURL   string
	Relay      node.RelayInfo
}

// HTTPGetResponse is the previous name for OutboundHTTPResult.
type HTTPGetResponse = OutboundHTTPResult

// HTTPGetViaOutbound executes an HTTP GET through the provided outbound and
// returns the response snapshot together with the relay identity of the
// connection that carried it. Timeout and cancellation are controlled solely
// by ctx.
func HTTPGetViaOutbound(
	ctx context.Context,
	outbound adapter.Outbound,
	url string,
	opts OutboundHTTPOptions,
) (OutboundHTTPResult, error) {
	return HTTPGetViaOutboundWithResponse(ctx, outbound, url, opts)
}

// HTTPGetViaOutboundWithResponse executes an HTTP GET through the provided
// outbound and returns the full response snapshot. It is the metadata-rich
// counterpart of HTTPGetViaOutbound; both share the same result type.
//
// The returned OutboundHTTPResult owns its body bytes and a cloned header map.
// The caller may read Body, Latency, StatusCode, Header, FinalURL, and Relay
// without lifetime concerns.
//
// Timeout and cancellation are controlled solely by ctx.
func HTTPGetViaOutboundWithResponse(
	ctx context.Context,
	outbound adapter.Outbound,
	url string,
	opts OutboundHTTPOptions,
) (result OutboundHTTPResult, err error) {
	if outbound == nil {
		return result, fmt.Errorf("outbound fetch: outbound is nil")
	}
	var relay atomic.Pointer[node.RelayInfo]
	var latency atomic.Int64
	defer func() {
		result.Latency = time.Duration(latency.Load())
		if info := relay.Load(); info != nil {
			result.Relay = *info
			err = info.WrapError(err)
		}
	}()

	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			conn, err := outbound.DialContext(WithoutHTTPTrace(ctx), network, M.ParseSocksaddr(addr))
			if err != nil {
				return nil, err
			}
			// Target TLS setup precedes GotConn and may fail. Retain the actual
			// proxy connection's identity as soon as its dial has completed.
			info := node.RelayInfoFromConn(conn)
			relay.Store(&info)
			if opts.OnConnLifecycle != nil {
				opts.OnConnLifecycle(ConnLifecycleOpen)
				return &connCloseHook{Conn: conn, onClose: func() { opts.OnConnLifecycle(ConnLifecycleClose) }}, nil
			}
			return conn, nil
		},
		DisableKeepAlives: true,
		ForceAttemptHTTP2: true,
	}

	client := &http.Client{
		Transport:     transport,
		CheckRedirect: opts.CheckRedirect,
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return result, err
	}

	userAgent := opts.UserAgent
	if userAgent == "" {
		userAgent = defaultOutboundUserAgent
	}
	req.Header.Set("User-Agent", userAgent)

	var start atomic.Pointer[time.Time]
	trace := &httptrace.ClientTrace{
		GetConn: func(string) { relay.Store(nil) },
		GotConn: func(conn httptrace.GotConnInfo) {
			info := node.RelayInfoFromConn(conn.Conn)
			relay.Store(&info)
		},
		TLSHandshakeStart: func() { now := time.Now(); start.Store(&now) },
		TLSHandshakeDone: func(_ tls.ConnectionState, err error) {
			if began := start.Load(); err == nil && began != nil {
				latency.Store(int64(time.Since(*began)))
			}
		},
	}
	req = req.WithContext(httptrace.WithClientTrace(ctx, trace))

	resp, err := client.Do(req)
	if err != nil {
		return result, err
	}
	defer resp.Body.Close()

	header := resp.Header.Clone()
	finalURL := resp.Request.URL.String()

	if opts.RequireStatusOK && resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return OutboundHTTPResult{
			Body:       body,
			StatusCode: resp.StatusCode,
			Header:     header,
			FinalURL:   finalURL,
		}, fmt.Errorf("outbound fetch: unexpected status %d from %s", resp.StatusCode, url)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return OutboundHTTPResult{
			Body:       nil,
			StatusCode: resp.StatusCode,
			Header:     header,
			FinalURL:   finalURL,
		}, err
	}

	return OutboundHTTPResult{
		Body:       body,
		StatusCode: resp.StatusCode,
		Header:     header,
		FinalURL:   finalURL,
	}, nil
}

// connCloseHook wraps a net.Conn and calls onClose exactly once on Close.
type connCloseHook struct {
	net.Conn
	onClose   func()
	closeOnce sync.Once
	closeErr  error
}

func (c *connCloseHook) Upstream() any { return c.Conn }

func (c *connCloseHook) Close() error {
	c.closeOnce.Do(func() {
		if c.onClose != nil {
			c.onClose()
		}
		c.closeErr = c.Conn.Close()
	})
	return c.closeErr
}

// SafeRedirectPolicy returns an http.Client CheckRedirect function that
// validates each redirect URL against basic shape-safety rules:
// absolute HTTPS, non-empty host, no userinfo, no fragment, no localhost.
//
// This is used by quality check (ResponseFetcher) HTTP callers to close
// the redirect-safety gap custom-target redirects. Legacy egress/latency
// probes do not use this policy and retain default redirect behavior.
func SafeRedirectPolicy(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return fmt.Errorf("redirect loop: too many redirects")
	}
	redirectURL := req.URL
	if redirectURL == nil {
		return fmt.Errorf("redirect with nil URL")
	}
	if !strings.EqualFold(redirectURL.Scheme, "https") {
		return fmt.Errorf("redirect to non-https scheme %q", redirectURL.Scheme)
	}
	if redirectURL.User != nil && redirectURL.User.String() != "" {
		return fmt.Errorf("redirect contains userinfo")
	}
	if redirectURL.Fragment != "" {
		return fmt.Errorf("redirect contains fragment")
	}
	host := strings.ToLower(redirectURL.Host)
	if host == "" {
		return fmt.Errorf("redirect to empty host")
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if host == "" {
		return fmt.Errorf("redirect to empty hostname")
	}
	if host == "localhost" || strings.HasPrefix(host, "localhost.") {
		return fmt.Errorf("redirect to localhost")
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
			ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() ||
			isDocumentationIP(ip) || isReservedIP(ip) {
			return fmt.Errorf("redirect to unsafe IP %q", redirectURL.Host)
		}
	}
	return nil
}
