package migrationfixture

import _ "embed"

//go:embed machine_colors_seed.sql
var machineColorsSeed string

func MachineColorSeed() []string {
	return groupStatements(machineColorsSeed)
}
