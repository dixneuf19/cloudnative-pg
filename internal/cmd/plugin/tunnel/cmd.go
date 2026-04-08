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
	"github.com/spf13/cobra"

	"github.com/cloudnative-pg/cloudnative-pg/internal/cmd/plugin"
)

// NewCmd creates the "tunnel" command
func NewCmd() *cobra.Command {
	var superuser bool
	var replica bool
	var localPort int

	cmd := &cobra.Command{
		Use:   "tunnel CLUSTER",
		Short: "Port-forward to a CloudNativePG cluster and print connection credentials",
		Long: `This command sets up a port-forward to a PostgreSQL Pod managed by CloudNativePG
and prints the environment variables needed to connect from your local machine.

By default, it reads the application user credentials from the cluster's "-app" secret.
Use --superuser to use the superuser credentials instead.

Example usage:

  # Start a tunnel and copy the exported env vars into your shell
  kubectl cnpg tunnel my-cluster

  # Use the superuser credentials
  kubectl cnpg tunnel my-cluster --superuser

  # Connect to a replica instead of the primary
  kubectl cnpg tunnel my-cluster --replica

  # Use a specific local port instead of auto-assigning one
  kubectl cnpg tunnel my-cluster --port 5432`,
		Args: cobra.ExactArgs(1),
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			return plugin.CompleteClusters(cmd.Context(), args, toComplete), cobra.ShellCompDirectiveNoFileComp
		},
		GroupID: plugin.GroupIDMiscellaneous,
		RunE: func(cmd *cobra.Command, args []string) error {
			options := CommandOptions{
				ClusterName: args[0],
				Namespace:   plugin.Namespace,
				Superuser:   superuser,
				Replica:     replica,
				LocalPort:   localPort,
			}

			return Run(cmd.Context(), options)
		},
	}

	cmd.Flags().BoolVar(
		&superuser,
		"superuser",
		false,
		"Use the superuser credentials instead of the application user",
	)

	cmd.Flags().BoolVar(
		&replica,
		"replica",
		false,
		"Connect to the first replica instead of the primary",
	)

	cmd.Flags().IntVar(
		&localPort,
		"port",
		0,
		"Local port to forward (0 for auto-assign)",
	)

	return cmd
}
