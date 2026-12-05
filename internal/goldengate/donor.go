package goldengate

import (
	_ "embed"
	"strings"
)

type DonorDiskMarkers struct {
	Scratch, Target string
}

//go:embed guest_disks.sh
var guestDisks string

func DonorAssemblyScript(bridge *LoopbackBridge, opts BuildOptions, releaseAssets ...string) string {
	opts.oclpBundleSHA = bridge.donorAssets[donorSources[0].ID].sha
	opts.codeidBundleSHA = bridge.donorAssets[donorSources[1].ID].sha
	return buildGuestAssemblyScript(bridge.GuestURL(), bridge.Token, opts, true, releaseAssets)
}

func init() {
	guestDisks = strings.ReplaceAll(guestDisks, "\r\n", "\n")
}
