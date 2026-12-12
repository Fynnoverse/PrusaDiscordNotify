module github.com/fynnoverse/prusadiscordnotify-connect

go 1.26.11

require (
	github.com/prusa3d/prusa-connect/sdk v0.0.0-00010101000000-000000000000
	gopkg.in/yaml.v3 v3.0.1
)

// The Prusa Connect SDK is not published yet; it is built from a checkout of
// prusa-connect (tag v0.1.0-beta.3) cloned into .core/ (make core).
replace github.com/prusa3d/prusa-connect/sdk => ./.core/sdk
