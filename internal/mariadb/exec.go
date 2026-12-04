package mariadb

import (
	"bytes"
	"context"
	"time"

	helper "github.com/openstack-k8s-operators/lib-common/modules/common/helper"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/remotecommand"
	"k8s.io/kubectl/pkg/scheme"
)

const (
	// defaultExecTimeout limits how long one exec into a pod can run. The
	// galera controller has a single worker, and the reconcile context has
	// no deadline. Without a limit, an exec that never returns stops every
	// Galera in the namespace from being reconciled. This can happen when
	// the container dies during the exec and the stream stays open until
	// the container runtime removes the container. The commands that run
	// under this limit (pgrep, echo, mysqld --version, mysql -e) finish in
	// well under a second.
	defaultExecTimeout = 60 * time.Second

	// RecoveryExecTimeout limits detect_last_commit.sh. That script runs
	// mysqld_safe --wsrep-recover, which can take minutes on a large
	// datadir. It still has a limit, so that a stuck exec cannot block the
	// controller forever.
	RecoveryExecTimeout = 10 * time.Minute
)

// ExecInPod - execs a command in a running pod and pass its output to a callback function
func ExecInPod(ctx context.Context, h *helper.Helper, config *rest.Config, namespace string, pod string, container string, cmd []string, fun func(*bytes.Buffer, *bytes.Buffer) error) error {
	return ExecInPodWithTimeout(ctx, h, config, namespace, pod, container, cmd, defaultExecTimeout, fun)
}

// ExecInPodWithTimeout - like ExecInPod, but the caller sets the timeout. Use
// it for commands that can take longer than defaultExecTimeout.
func ExecInPodWithTimeout(ctx context.Context, h *helper.Helper, config *rest.Config, namespace string, pod string, container string, cmd []string, timeout time.Duration, fun func(*bytes.Buffer, *bytes.Buffer) error) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req := h.GetKClient().CoreV1().RESTClient().Post().Resource("pods").Name(pod).Namespace(namespace).SubResource("exec").Param("container", container)
	req.VersionedParams(
		&corev1.PodExecOptions{
			Command: cmd,
			Stdin:   false,
			Stdout:  true,
			Stderr:  true,
			TTY:     false,
		},
		scheme.ParameterCodec,
	)

	exec, err := remotecommand.NewSPDYExecutor(config, "POST", req.URL())
	if err != nil {
		return err
	}

	var stdout, stderr bytes.Buffer
	err = exec.StreamWithContext(ctx, remotecommand.StreamOptions{
		Stdin:  nil,
		Stdout: &stdout,
		Stderr: &stderr,
		Tty:    false,
	})

	if err != nil {
		return err
	}

	return fun(&stdout, &stderr)
}
