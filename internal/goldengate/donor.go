package goldengate

// The new SATA disk is the only blank internal physical disk of the requested size.
const findTargetScript = `find_target() {
    "$python" -I -B - "$1" <<'PY'
import plistlib
import subprocess
import sys
listing = plistlib.loads(subprocess.check_output(["/usr/sbin/diskutil", "list", "-plist", "internal", "physical"]))
size = int(sys.argv[1]) * (1 << 30)
targets = [d["DeviceIdentifier"] for d in listing["AllDisksAndPartitions"]
           if d["Size"] == size and not d.get("Partitions") and not d.get("Content")]
if len(targets) != 1:
    sys.exit("Expected one blank internal Golden Gate target disk of the requested size")
print(targets[0])
PY
}
`

func DonorAssemblyScript(bridge *LoopbackBridge, opts BuildOptions, releaseAssets ...string) string {
	return buildGuestAssemblyScript(bridge.GuestURL(), bridge.Token, opts, true, releaseAssets)
}
