// Package fetch downloads the CLDR files langtag's generators read.
package fetch

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"time"

	"github.com/cplieger/go/httpclient/v2"
)

// client bounds each attempt; a redirect is followed only to the same host.
var client = httpclient.New(2 * time.Minute)

// attempts is how many times Get asks before it fails: the monthly refresh
// reads a dozen files, and one transient 5xx or a failed connection should
// not cost a run.
const attempts = 3

// Get returns the body at url, requested with header, retrying retryable statuses
// and transient errors, an incomplete response body included. It refuses a
// status other than 2xx, and a body over limit bytes with a
// *httpclient.ResponseTooLargeError, which it stops reading once limit+1
// bytes arrive.
func Get(ctx context.Context, url string, header http.Header, limit int) ([]byte, error) {
	body, err := httpclient.GetBytes(ctx, client, url,
		httpclient.WithMaxAttempts(attempts),
		httpclient.WithMaxBodyBytes(int64(limit)),
		httpclient.WithHeaders(func(r *http.Request) { maps.Copy(r.Header, header) }),
	)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", url, err)
	}
	return body, nil
}
