package feed

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"syscall"
	"time"
)

var (
	ErrTimeout = errors.New("feed: timeout")
	ErrRefused = errors.New("feed: connection refused")
	ErrHTTP    = errors.New("feed: unexpected HTTP status")
	ErrNoFile  = errors.New("feed: file not found")
)

// Fetcher reads the document from a file or polls it from a URL (exactly one of the two is set).
type Fetcher struct {
	URL     string
	File    string
	Headers map[string]string // extra request headers for URL (for example Authorization)
	Timeout time.Duration
	Clock   func() time.Time // nil = time.Now
	Client  *http.Client     // nil = http.DefaultClient
}

// Result is one successful fetch.
type Result struct {
	Doc Doc
	RTT time.Duration // how long the read took
	// Ref is "now" on the clock the document's timestamps are measured against: the document's own
	// "now" when given (so clock skew between the two machines does not matter), else the local clock.
	Ref int64
	// Age is how old the data already was at fetch time: Ref − generated_at, or the file's age when a
	// file gives no generated_at, or 0 when a URL gives none (then only reachability is checked).
	Age time.Duration
}

func (f *Fetcher) now() time.Time {
	if f.Clock != nil {
		return f.Clock()
	}
	return time.Now()
}

// Fetch reads and parses the document. The whole exchange is bounded by Timeout.
func (f *Fetcher) Fetch(ctx context.Context) (Result, error) {
	if f.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, f.Timeout)
		defer cancel()
	}
	t0 := time.Now()
	var raw []byte
	var mtime time.Time
	var err error
	if f.File != "" {
		raw, mtime, err = readFile(f.File)
	} else {
		raw, err = f.get(ctx)
	}
	if err != nil {
		return Result{}, classify(err)
	}
	res := Result{RTT: time.Since(t0)}
	if res.Doc, err = Parse(raw); err != nil {
		return Result{}, err
	}
	local := f.now()
	res.Ref = local.Unix()
	if res.Doc.Now > 0 {
		res.Ref = res.Doc.Now
	}
	switch {
	case res.Doc.GeneratedAt > 0:
		res.Age = time.Duration(res.Ref-res.Doc.GeneratedAt) * time.Second
	case !mtime.IsZero():
		res.Age = local.Sub(mtime)
	}
	return res, nil
}

func readFile(path string) ([]byte, time.Time, error) {
	fh, err := os.Open(path)
	if err != nil {
		return nil, time.Time{}, err
	}
	defer fh.Close()
	st, err := fh.Stat()
	if err != nil {
		return nil, time.Time{}, err
	}
	raw, err := io.ReadAll(io.LimitReader(fh, MaxBytes+1))
	return raw, st.ModTime(), err
}

func (f *Fetcher) get(ctx context.Context) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.URL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "deskpanel")
	for k, v := range f.Headers {
		req.Header.Set(k, v)
	}
	c := f.Client
	if c == nil {
		c = http.DefaultClient
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: %d", ErrHTTP, resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, MaxBytes+1))
}

func classify(err error) error {
	var ne net.Error
	switch {
	case errors.Is(err, ErrHTTP):
		return err
	case errors.Is(err, os.ErrNotExist):
		return fmt.Errorf("%w: %v", ErrNoFile, err)
	case errors.Is(err, syscall.ECONNREFUSED):
		return fmt.Errorf("%w: %v", ErrRefused, err)
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return fmt.Errorf("%w: %v", ErrTimeout, err)
	}
	return err
}

// ErrLabel is the short label shown on the No signal scene.
func ErrLabel(err error) string {
	switch {
	case errors.Is(err, ErrTimeout):
		return "timeout"
	case errors.Is(err, ErrRefused):
		return "refused"
	case errors.Is(err, ErrHTTP):
		return "http status"
	case errors.Is(err, ErrNoFile):
		return "no file"
	case errors.Is(err, ErrBadJSON), errors.Is(err, ErrVersion):
		return "bad data"
	}
	return "error"
}
