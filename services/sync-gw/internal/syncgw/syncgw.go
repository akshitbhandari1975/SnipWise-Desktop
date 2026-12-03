// Package syncgw is reserved for the phase 3 sync gateway.
//
// It exists in the plan because one capability will be needed then and is
// worth deciding now: relaying *op headers* between devices, never op content.
//
// The distinction is the whole design. A device publishes the metadata that
// lets peers fetch directly — device id, lamport high-water mark, segment
// count, and where the segments live — and the server forwards that. Ops
// themselves are fetched device to device. So the server learns that two
// devices exist and roughly how much they have written, and nothing about
// what they wrote.
//
// For the paid tier this service also proxies blob *sizes* so hard byte
// enforcement becomes possible, which is only legitimate because the paid
// path already routes user bytes through infrastructure we pay for. It must
// never be extended to the free tier, where it would reintroduce the egress
// bill that makes the free tier possible at all.
package syncgw

import "errors"

// ErrNotImplemented is returned until phase 3. It exists so that a caller wired
// up early gets a clear signal rather than a silent no-op.
var ErrNotImplemented = errors.New("syncgw: not implemented until phase 3")
