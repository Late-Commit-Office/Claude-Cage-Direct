package appupdate

// Community fork: the official updater would replace this build with the
// official release, so it reports "up to date" without contacting GitHub.
// Test binaries keep the real updater so upstream's tests run unchanged.

import "testing"

var updatesDisabled = !testing.Testing()

const updatesDisabledMessage = "此版本为社区修改版，已关闭自动更新；请到该修改版的 GitHub Releases 页面下载新版本"

func reportUpdatesDisabled(state *State, emit func()) int {
	state.Phase, state.Message = "current", updatesDisabledMessage
	emit()
	return 0
}
