//go:build !functional && !integration

package ocppjws_test

import (
	"fmt"

	ocppjws "github.com/evcorehq/ocppj-ws"
)

// The station offers OCPP 2.1 first and OCPP 2.0.1 second. A CSMS that
// supports only OCPP 2.0.1 agrees to the station's second choice.
func ExampleNegotiate() {
	offered := []string{"ocpp2.1", "ocpp2.0.1"}
	supported := []string{"ocpp2.0.1"}

	fmt.Println(ocppjws.Negotiate(offered, supported))
	// Output: ocpp2.0.1
}
