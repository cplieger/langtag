module github.com/cplieger/langtag/v3/internal/gen

go 1.27.5

require (
	github.com/cplieger/go/filesafe v1.3.0-dev.24
	github.com/cplieger/go/httpclient/v2 v2.0.0-dev.39
	github.com/cplieger/langtag/v3 v3.0.0-00010101000000-000000000000
	golang.org/x/text v0.45.0
)

require (
	github.com/cplieger/go/proxyrule v1.0.0-dev.2 // indirect
	github.com/cplieger/go/urlform v1.3.0-dev.5 // indirect
	golang.org/x/net v0.65.0 // indirect
)

replace github.com/cplieger/langtag/v3 => ../..
