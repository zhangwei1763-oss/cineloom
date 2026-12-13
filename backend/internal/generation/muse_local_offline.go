package generation

import (
	"errors"
	"net"
	"net/url"
	"strings"
	"syscall"
)

const museOfflineReason = "本机 Muse2API 服务已掉线"
const museRestartHint = "请重启 Muse2API 服务（若由终端启动，请回到原终端重启）"

type museLocalOfflineError struct {
	taskID string
	cause  error
}

func (e museLocalOfflineError) Error() string { return e.failure().UserMessage() }
func (e museLocalOfflineError) Unwrap() error { return e.cause }

func (e museLocalOfflineError) failure() Failure {
	if e.taskID != "" {
		return normalizeFailure(Failure{Category: CategorySubmissionUncertain, TaskID: e.taskID,
			Reason: museOfflineReason + "，无法查询已提交的任务",
			Action: museRestartHint + "，再查询原任务，不要重复生成"})
	}
	return normalizeFailure(Failure{Category: CategoryRequestNotSent,
		Reason: museOfflineReason + "，本次请求尚未提交", Action: museRestartHint + "后重试"})
}

// Only a refusal at the configured local Muse endpoint proves the local API
// is unreachable. An upstream HTTP error, proxy failure, timeout, or reset
// after a POST is not evidence that the local service is stopped.
func asMuseLocalOffline(config Config, adapterID, taskID string, err error) (museLocalOfflineError, bool) {
	if adapterID != "muse-local-image" && adapterID != "muse-local-video" {
		return museLocalOfflineError{}, false
	}
	var target *url.Error
	var dial *net.OpError
	if !errors.Is(err, syscall.ECONNREFUSED) || !errors.As(err, &target) || !errors.As(err, &dial) ||
		dial.Op != "dial" || dial.Addr == nil || !SameProviderOrigin(config.BaseURL, target.URL) {
		return museLocalOfflineError{}, false
	}
	base, parseErr := url.Parse(strings.TrimSpace(config.BaseURL))
	if parseErr != nil {
		return museLocalOfflineError{}, false
	}
	host := base.Hostname()
	if ip := net.ParseIP(host); !strings.EqualFold(host, "localhost") && (ip == nil || !ip.IsLoopback()) {
		return museLocalOfflineError{}, false
	}
	dialHost, dialPort, addrErr := net.SplitHostPort(dial.Addr.String())
	port := base.Port()
	if port == "" {
		port = "80"
		if base.Scheme == "https" {
			port = "443"
		}
	}
	if ip := net.ParseIP(dialHost); addrErr != nil || ip == nil || !ip.IsLoopback() || dialPort != port {
		return museLocalOfflineError{}, false
	}
	if strings.TrimSpace(taskID) == "" {
		var unsent RequestNotSentError
		if !errors.As(err, &unsent) {
			return museLocalOfflineError{}, false
		}
	}
	return museLocalOfflineError{taskID: strings.TrimSpace(taskID), cause: err}, true
}
