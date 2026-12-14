module github.com/cplieger/langtag/v3/internal/gen

go 1.27.5

require (
	github.com/cplieger/go/filesafe v1.3.0-dev.4
	github.com/cplieger/langtag/v3 v3.0.0-00010101000000-000000000000
)

require golang.org/x/text v0.45.0 // indirect

replace github.com/cplieger/langtag/v3 => ../..
