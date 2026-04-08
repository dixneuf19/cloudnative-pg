/*
Copyright © contributors to CloudNativePG, established as
CloudNativePG a Series of LF Projects, LLC.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.

SPDX-License-Identifier: Apache-2.0
*/

package tunnel

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"syscall"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/tools/portforward"
	"k8s.io/client-go/transport/spdy"
	"sigs.k8s.io/controller-runtime/pkg/client"

	apiv1 "github.com/cloudnative-pg/cloudnative-pg/api/v1"
	"github.com/cloudnative-pg/cloudnative-pg/internal/cmd/plugin"
	"github.com/cloudnative-pg/cloudnative-pg/pkg/specs"
	"github.com/cloudnative-pg/cloudnative-pg/pkg/utils"
)

// CommandOptions are the options for the tunnel command
type CommandOptions struct {
	ClusterName string
	Namespace   string
	Superuser   bool
	Replica     bool
	LocalPort   int
}

// credentials holds the extracted secret data
type credentials struct {
	Username string
	Password string
	DBName   string
}

// Run executes the tunnel command: fetches credentials, starts port-forward,
// prints env exports, and blocks until interrupted
func Run(ctx context.Context, options CommandOptions) error {
	cluster, err := getCluster(ctx, options.ClusterName)
	if err != nil {
		return err
	}

	creds, err := getCredentials(ctx, cluster, options.Superuser)
	if err != nil {
		return err
	}

	podName, err := getPodName(ctx, options.ClusterName, options.Replica)
	if err != nil {
		return err
	}

	portMap := fmt.Sprintf("%d:5432", options.LocalPort)
	stopCh := make(chan struct{})
	readyCh := make(chan struct{})

	fw, err := newPortForwarder(podName, portMap, stopCh, readyCh)
	if err != nil {
		return err
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- fw.ForwardPorts()
	}()

	select {
	case <-readyCh:
	case err := <-errCh:
		return fmt.Errorf("port-forward failed: %w", err)
	}

	ports, err := fw.GetPorts()
	if err != nil {
		return fmt.Errorf("could not get forwarded port: %w", err)
	}
	localPort := strconv.Itoa(int(ports[0].Local))

	printExports(creds, localPort)

	// Wait for interrupt or port-forward failure
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case <-sigCh:
		fmt.Fprintln(os.Stderr, "\nShutting down tunnel...")
		close(stopCh)
	case err := <-errCh:
		if err != nil {
			return fmt.Errorf("port-forward error: %w", err)
		}
	}

	return nil
}

func getCluster(ctx context.Context, name string) (*apiv1.Cluster, error) {
	var cluster apiv1.Cluster
	if err := plugin.Client.Get(ctx, client.ObjectKey{
		Name:      name,
		Namespace: plugin.Namespace,
	}, &cluster); err != nil {
		return nil, fmt.Errorf("could not get cluster %q: %w", name, err)
	}
	return &cluster, nil
}

func getCredentials(ctx context.Context, cluster *apiv1.Cluster, superuser bool) (*credentials, error) {
	secretName := cluster.GetApplicationSecretName()
	if superuser {
		secretName = cluster.GetSuperuserSecretName()
	}

	var secret corev1.Secret
	if err := plugin.Client.Get(ctx, client.ObjectKey{
		Name:      secretName,
		Namespace: plugin.Namespace,
	}, &secret); err != nil {
		return nil, fmt.Errorf("could not get secret %q: %w", secretName, err)
	}

	return &credentials{
		Username: string(secret.Data["username"]),
		Password: string(secret.Data["password"]),
		DBName:   string(secret.Data["dbname"]),
	}, nil
}

func getPodName(ctx context.Context, clusterName string, replica bool) (string, error) {
	var pods corev1.PodList
	if err := plugin.Client.List(
		ctx,
		&pods,
		client.MatchingLabels{utils.ClusterLabelName: clusterName},
		client.InNamespace(plugin.Namespace),
	); err != nil {
		return "", err
	}

	if len(pods.Items) == 0 {
		return "", fmt.Errorf("no pods found for cluster %q", clusterName)
	}

	targetRole := specs.ClusterRoleLabelPrimary
	if replica {
		targetRole = specs.ClusterRoleLabelReplica
	}

	for i := range pods.Items {
		podRole, _ := utils.GetInstanceRole(pods.Items[i].Labels)
		if podRole == targetRole {
			return pods.Items[i].Name, nil
		}
	}

	return "", fmt.Errorf("no pod with role %q found for cluster %q", targetRole, clusterName)
}

func newPortForwarder(
	podName, portMap string,
	stopCh, readyCh chan struct{},
) (*portforward.PortForwarder, error) {
	req := plugin.ClientInterface.CoreV1().
		RESTClient().
		Post().
		Resource("pods").
		Namespace(plugin.Namespace).
		Name(podName).
		SubResource("portforward")

	transport, upgrader, err := spdy.RoundTripperFor(plugin.Config)
	if err != nil {
		return nil, fmt.Errorf("could not create round tripper: %w", err)
	}

	dialer := spdy.NewDialer(upgrader, &http.Client{Transport: transport}, "POST", req.URL())

	return portforward.New(
		dialer,
		[]string{portMap},
		stopCh,
		readyCh,
		io.Discard,
		os.Stderr,
	)
}

func printExports(creds *credentials, localPort string) {
	pgURI := url.URL{
		Scheme: "postgresql",
		User:   url.UserPassword(creds.Username, creds.Password),
		Host:   fmt.Sprintf("localhost:%s", localPort),
		Path:   creds.DBName,
	}

	fmt.Fprintln(os.Stderr, "\n# Tunnel is ready. Export these variables to connect:")
	fmt.Printf("export PGHOST=localhost\n")
	fmt.Printf("export PGPORT=%s\n", localPort)
	fmt.Printf("export PGDATABASE=%s\n", creds.DBName)
	fmt.Printf("export PGUSER=%s\n", creds.Username)
	fmt.Printf("export PGPASSWORD=%s\n", creds.Password)
	fmt.Printf("export DATABASE_URL=%s\n", pgURI.String())
	fmt.Fprintln(os.Stderr, "")
	fmt.Fprintln(os.Stderr, "# Or connect directly with:")
	fmt.Fprintf(os.Stderr, "#   psql %s\n", pgURI.String())
	fmt.Fprintln(os.Stderr, "\n# Press Ctrl+C to stop the tunnel.")
}
