package secretuse

// Reuse the private launch and consumer probes in the external test package.
// ownerproof imports secretuse, so the composition cannot live in this package.
var (
	PrepareLaunch = prepare
	RootEvidence  = root
	BuildSandbox  = buildSandbox
	ProbeCommand  = command
	ValidInput    = validInput
)

type TestConsumer = consumer
