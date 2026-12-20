// Package glorious implements the configuration protocols of Glorious Model O mice:
//
//   - SinoWealth (wired Model O / O- 258A:0036, Model O Eternal 3794:A000): one config
//     block read and written whole through feature reports 4 (or 6) and 5.
//   - Core (Model O / O- / O Pro Wireless, Model O 2 PRO, 4K/8K): 64-byte command
//     feature reports on usage page 0xFFFF, usage 0.
//
// See PROTOCOL.md for the wire formats and sources.
package glorious

import (
	"errors"
	"fmt"
)

// Transport is an open HID interface. Feature reports start with the report ID byte (0 if unnumbered).
type Transport interface {
	SendFeatureReport(report []byte) error
	GetFeatureReport(buf []byte) (int, error)
}

// Protocol is the configuration protocol family.
type Protocol int

const (
	ProtocolSinowealth Protocol = iota + 1
	ProtocolCore
)

// Model describes a supported mouse or receiver.
type Model struct {
	Name     string
	Protocol Protocol
	Receiver bool
	MaxDPI   int
	// PollingRates in Hz, ascending.
	PollingRates []int
	// NewLayout: Model O 2 PRO generation; polling and lift-off writes carry the profile.
	NewLayout bool
}

var (
	rates1K = []int{125, 250, 500, 1000}
	rates8K = []int{125, 250, 500, 1000, 2000, 4000, 8000}
)

// ID is a USB vendor and product ID pair.
type ID struct{ VID, PID uint16 }

// Models lists the supported devices.
var Models = map[ID]Model{
	{0x258A, 0x0036}: {Name: "Model O", Protocol: ProtocolSinowealth, MaxDPI: 12000, PollingRates: rates1K},
	{0x3794, 0xA000}: {Name: "Model O Eternal", Protocol: ProtocolSinowealth, MaxDPI: 12000, PollingRates: rates1K},

	{0x258A, 0x2011}: {Name: "Model O Wireless", Protocol: ProtocolCore, MaxDPI: 19000, PollingRates: rates1K},
	{0x258A, 0x2022}: {Name: "Model O Wireless", Protocol: ProtocolCore, Receiver: true, MaxDPI: 19000, PollingRates: rates1K},
	{0x258A, 0x2013}: {Name: "Model O- Wireless", Protocol: ProtocolCore, MaxDPI: 19000, PollingRates: rates1K},
	{0x258A, 0x2024}: {Name: "Model O- Wireless", Protocol: ProtocolCore, Receiver: true, MaxDPI: 19000, PollingRates: rates1K},
	{0x258A, 0x2015}: {Name: "Model O Pro Wireless", Protocol: ProtocolCore, MaxDPI: 26000, PollingRates: rates1K},
	{0x258A, 0x2027}: {Name: "Model O Pro Wireless", Protocol: ProtocolCore, Receiver: true, MaxDPI: 26000, PollingRates: rates1K},
	{0x258A, 0x2019}: {Name: "Model O 2 PRO", Protocol: ProtocolCore, MaxDPI: 26000, PollingRates: rates1K, NewLayout: true},
	{0x258A, 0x2033}: {Name: "Model O 2 PRO", Protocol: ProtocolCore, Receiver: true, MaxDPI: 26000, PollingRates: rates1K, NewLayout: true},
	{0x258A, 0x201B}: {Name: "Model O 2 PRO 4K/8K", Protocol: ProtocolCore, MaxDPI: 26000, PollingRates: rates8K, NewLayout: true},
	{0x258A, 0x2035}: {Name: "Model O 2 PRO 4K/8K", Protocol: ProtocolCore, Receiver: true, MaxDPI: 26000, PollingRates: rates8K, NewLayout: true},
}

// Vendor collection of the Core protocol.
const (
	CoreUsagePage = 0xFFFF
	CoreUsage     = 0x0000
)

var (
	// ErrNoReply means the mouse did not answer (asleep or out of range behind a receiver).
	ErrNoReply = errors.New("glorious: mouse not answering")
	errShort   = errors.New("glorious: short report")
)

func errStatus(op byte, status byte) error {
	return fmt.Errorf("glorious: command 0x%02x failed with status 0x%02x", op, status)
}
