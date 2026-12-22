module github.com/ohsu-comp-bio/funnel-plugins

go 1.27.3

require (
	github.com/calypr/funnel v0.12.3
	github.com/hashicorp/go-hclog v1.6.3
	github.com/hashicorp/go-plugin v1.8.0
	google.golang.org/protobuf v1.36.12
)

require (
	github.com/fatih/color v1.19.0 // indirect
	github.com/golang/protobuf v1.5.4 // indirect
	github.com/hashicorp/yamux v0.1.2 // indirect
	github.com/mattn/go-colorable v0.1.16 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/oklog/run v1.2.0 // indirect
	golang.org/x/net v0.62.0 // indirect
	golang.org/x/sys v0.49.0 // indirect
	golang.org/x/text v0.43.0 // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20261104224025-d1e00e9f33ab // indirect
	google.golang.org/grpc v1.85.0 // indirect
)

// TODO: Remove this replace once the uc-cdis/funnel calypr-v0.12.3 changes
// (e.g. S3MountedWrite.SkipPublicationCheck) are released in calypr/funnel.
// Go pins branches to a commit; run `make update-funnel` to move to the branch's latest commit.
replace github.com/calypr/funnel => github.com/uc-cdis/funnel v0.12.3-0.20261222174423-323f03e0a1d0
