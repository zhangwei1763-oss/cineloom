package desktopupdate

import (
	"fmt"
	"strconv"
	"strings"
)

// Stable manifests omit channel to remain readable by v1.2.0.
func releaseVersion(s string) (versionTriple, int, error) {
	base, n, beta := strings.Cut(s, "-beta.")
	v, err := parseStableVersion(base)
	if err != nil || !beta {
		return v, 0, err
	}
	i, e := strconv.Atoi(n)
	if e != nil || i <= 0 || strconv.Itoa(i) != n {
		return v, 0, fmt.Errorf("测试版本号无效")
	}
	return v, i, nil
}
func IsBeta(s string) bool { _, n, err := releaseVersion(s); return err == nil && n > 0 }
func UpdateTag(platform, version string) string {
	if IsBeta(version) {
		return "updates-beta-" + platform
	}
	return "updates-" + platform
}
