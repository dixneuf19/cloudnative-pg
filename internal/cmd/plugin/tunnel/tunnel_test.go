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
	"os"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("tunnel command", func() {
	Describe("printExports", func() {
		It("prints correct export statements", func() {
			creds := &credentials{
				Username: "app",
				Password: "s3cret",
				DBName:   "mydb",
			}

			// Capture stdout
			r, w, err := os.Pipe()
			Expect(err).NotTo(HaveOccurred())

			origStdout := os.Stdout
			os.Stdout = w

			printExports(creds, "54321")

			w.Close()
			os.Stdout = origStdout

			var buf [4096]byte
			n, _ := r.Read(buf[:])
			output := string(buf[:n])

			Expect(output).To(ContainSubstring("export PGHOST=localhost"))
			Expect(output).To(ContainSubstring("export PGPORT=54321"))
			Expect(output).To(ContainSubstring("export PGDATABASE=mydb"))
			Expect(output).To(ContainSubstring("export PGUSER=app"))
			Expect(output).To(ContainSubstring("export PGPASSWORD=s3cret"))
			Expect(output).To(ContainSubstring("export DATABASE_URL=postgresql://app:s3cret@localhost:54321/mydb"))
		})

		It("properly URL-encodes special characters in password", func() {
			creds := &credentials{
				Username: "app",
				Password: "p@ss w/rd",
				DBName:   "mydb",
			}

			r, w, err := os.Pipe()
			Expect(err).NotTo(HaveOccurred())

			origStdout := os.Stdout
			os.Stdout = w

			printExports(creds, "15432")

			w.Close()
			os.Stdout = origStdout

			var buf [4096]byte
			n, _ := r.Read(buf[:])
			output := string(buf[:n])

			// The DATABASE_URL should have the password URL-encoded
			for _, line := range strings.Split(output, "\n") {
				if strings.HasPrefix(line, "export DATABASE_URL=") {
					uri := strings.TrimPrefix(line, "export DATABASE_URL=")
					Expect(uri).To(ContainSubstring("p%40ss%20w%2Frd"))
					break
				}
			}

			// But PGPASSWORD should be the raw password for psql compatibility
			Expect(output).To(ContainSubstring("export PGPASSWORD=p@ss w/rd"))
		})
	})
})
