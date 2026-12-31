// Command require validates ENDPOINTELF_LICENSE_PUBLIC_KEY for release builds.
// It never prints the configured value.
package main

import (
	"fmt"
	"os"

	"github.com/EndpointElf/EndpointElf/internal/license"
)

func main() {
	if err := license.CheckReleasePublicKeys(os.Getenv("ENDPOINTELF_LICENSE_PUBLIC_KEY")); err != nil {
		fmt.Fprintln(os.Stderr, "ERROR: ENDPOINTELF_LICENSE_PUBLIC_KEY is unset or invalid; refusing to build without a verifying public key.")
		os.Exit(1)
	}
}
