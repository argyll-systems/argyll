module github.com/argyll-systems/argyll/examples/notification-sender

go 1.27.4

require (
	github.com/argyll-systems/argyll/engine v0.0.0-20261214084029-22126abc77d5
	github.com/argyll-systems/argyll/sdk/go v0.0.0-20261214084029-22126abc77d5
)

require (
	github.com/BurntSushi/toml v1.6.0 // indirect
	github.com/argyll-systems/argex v0.2.1-0.20261214133930-7d0715a3c6cb // indirect
	golang.org/x/exp/typeparams v0.0.0-20260824195058-e88cd73687aa // indirect
	golang.org/x/mod v0.43.0 // indirect
	golang.org/x/oauth2 v0.38.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/telemetry v0.0.0-20261116191925-e77a43154acb // indirect
	golang.org/x/tools v0.53.0 // indirect
	honnef.co/go/tools v0.8.2 // indirect
)

tool (
	github.com/argyll-systems/argyll/sdk/go/gen/cmd/argyll-gen
	golang.org/x/tools/cmd/goimports
	honnef.co/go/tools/cmd/staticcheck
)

replace github.com/argyll-systems/argyll/engine => ../../engine

replace github.com/argyll-systems/argyll/sdk/go => ../../sdk/go
