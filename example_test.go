//go:build !functional && !integration

package ocppws_test

import (
	"fmt"

	"github.com/evcorehq/ocppws"
)

// The station offers OCPP 2.1 first and OCPP 2.0.1 second. A CSMS that
// supports only OCPP 2.0.1 agrees to the station's second choice.
func ExampleNegotiate() {
	offered := []string{"ocpp2.1", "ocpp2.0.1"}
	supported := []string{"ocpp2.0.1"}

	fmt.Println(ocppws.Negotiate(offered, supported))
	// Output: ocpp2.0.1
}
