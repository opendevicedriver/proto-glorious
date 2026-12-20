package glorious

import (
	"fmt"
	"time"
)

// Core protocol: 64-byte unnumbered feature reports (65 bytes with the report ID 0).
//
// Request:  [0, 0, 0, target, len, category, opcode, payload...]
// Response: [0, status, ..., opcode echo at 6, payload from 7]
const (
	coreReportLen = 65

	coreTargetMouse = 0x02

	coreCatSystem = 0x00
	coreCatSensor = 0x01

	coreFirmware   = 0x81
	coreBattery    = 0x83
	coreProfileGet = 0x85

	corePollingSet   = 0x00
	corePollingSetV2 = 0x0A
	coreDPISet       = 0x01
	coreLODSet       = 0x08
	corePollingGet   = 0x80
	coreDPIGet       = 0x81
	coreActiveDPIGet = 0x82
	coreLODGet       = 0x88

	coreOK       = 0xA1
	coreBusy     = 0xA0
	coreNoDevice = 0xA4
)

var coreRate = map[int]byte{125: 0x08, 250: 0x04, 500: 0x02, 1000: 0x01, 2000: 0x20, 4000: 0x40, 8000: 0x80}

// CoreClient talks to the vendor collection (0xFFFF/0) of a Core-protocol mouse or receiver.
type CoreClient struct {
	t     Transport
	model Model
	// Delay between writing a request and reading the answer. The receiver needs
	// 50-100 ms to relay a request to the mouse.
	Delay    time.Duration
	Attempts int
}

// NewCoreClient wraps an open vendor collection.
func NewCoreClient(t Transport, m Model) *CoreClient {
	return &CoreClient{t: t, model: m, Delay: 80 * time.Millisecond, Attempts: 3}
}

// EncodeCore builds a request report.
func EncodeCore(target, category, opcode byte, payload []byte) ([]byte, error) {
	if len(payload) > coreReportLen-7 {
		return nil, fmt.Errorf("glorious: payload of %d bytes too long", len(payload))
	}
	b := make([]byte, coreReportLen)
	b[3] = target
	b[4] = byte(len(payload))
	b[5] = category
	b[6] = opcode
	copy(b[7:], payload)
	return b, nil
}

// decodeCore returns the response starting at the status byte (report ID removed).
func decodeCore(raw []byte, opcode byte) ([]byte, error) {
	if len(raw) < 7 {
		return nil, errShort
	}
	// Report ID 0 first, then status; the opcode echo sits at 6.
	if raw[6] == opcode {
		return raw[1:], nil
	}
	if raw[5] == opcode { // a backend that strips the report ID
		return raw, nil
	}
	return nil, fmt.Errorf("glorious: no echo of command 0x%02x", opcode)
}

func (c *CoreClient) write(category, opcode byte, payload []byte) error {
	req, err := EncodeCore(coreTargetMouse, category, opcode, payload)
	if err != nil {
		return err
	}
	if err := c.t.SendFeatureReport(req); err != nil {
		return err
	}
	time.Sleep(c.Delay)
	return nil
}

// query sends a request and reads the answer; d[0] is the status, d[5] the opcode echo.
func (c *CoreClient) query(category, opcode byte, payload []byte) ([]byte, error) {
	var last error = ErrNoReply
	for a := 0; a < c.Attempts; a++ {
		if err := c.write(category, opcode, payload); err != nil {
			return nil, err
		}
		raw := make([]byte, coreReportLen)
		n, err := c.t.GetFeatureReport(raw)
		if err != nil {
			return nil, err
		}
		d, err := decodeCore(raw[:n], opcode)
		if err != nil {
			last = err
			continue
		}
		switch d[0] {
		case coreOK:
			return d, nil
		case coreNoDevice:
			return nil, ErrNoReply
		case coreBusy:
			last = ErrNoReply
		default:
			last = errStatus(opcode, d[0])
		}
		time.Sleep(40 * time.Millisecond)
	}
	return nil, last
}

func byteAt(d []byte, i int) byte {
	if i < len(d) {
		return d[i]
	}
	return 0
}

// Firmware returns the mouse firmware version "a.b.c.d".
func (c *CoreClient) Firmware() (string, error) {
	d, err := c.query(coreCatSystem, coreFirmware, []byte{0, 0, 0})
	if err != nil {
		return "", err
	}
	if len(d) < 10 {
		return "", errShort
	}
	return fmt.Sprintf("%d.%d.%d.%d", d[6], d[7], d[8], d[9]), nil
}

// Battery returns the charge percent and whether it is charging.
func (c *CoreClient) Battery() (percent int, charging bool, err error) {
	d, err := c.query(coreCatSystem, coreBattery, []byte{0, 0})
	if err != nil {
		return 0, false, err
	}
	p := int(byteAt(d, 7))
	if p == 0 {
		p = 1 // Glorious CORE shows a reported 0 as 1 %
	}
	if p > 100 {
		return 0, false, fmt.Errorf("glorious: battery %d%% out of range", p)
	}
	return p, byteAt(d, 6) != 0, nil
}

// Profile returns the active profile (1-based).
func (c *CoreClient) Profile() (byte, error) {
	d, err := c.query(coreCatSystem, coreProfileGet, []byte{0})
	if err != nil {
		return 0, err
	}
	p := byteAt(d, 6)
	if p < 1 || p > 5 {
		return 0, fmt.Errorf("glorious: bad profile %d", p)
	}
	return p, nil
}

func (c *CoreClient) stages(profile byte) ([]int, error) {
	d, err := c.query(coreCatSensor, coreDPIGet, []byte{profile, 0})
	if err != nil {
		return nil, err
	}
	n := int(byteAt(d, 7))
	if n < 1 || n > 8 {
		return nil, fmt.Errorf("glorious: bad DPI stage count %d", n)
	}
	out := make([]int, n)
	for i := range out {
		out[i] = int(byteAt(d, 8+4*i))<<8 | int(byteAt(d, 9+4*i))
	}
	return out, nil
}

func (c *CoreClient) activeStage(profile byte) (int, error) {
	d, err := c.query(coreCatSensor, coreActiveDPIGet, []byte{profile, 0})
	if err != nil {
		return 0, err
	}
	s := int(byteAt(d, 7))
	if s < 1 || s > 8 {
		return 0, fmt.Errorf("glorious: bad active DPI stage %d", s)
	}
	return s, nil
}

// DPI returns the DPI of the active stage.
func (c *CoreClient) DPI() (int, error) {
	p, err := c.Profile()
	if err != nil {
		return 0, err
	}
	st, err := c.stages(p)
	if err != nil {
		return 0, err
	}
	a, err := c.activeStage(p)
	if err != nil {
		return 0, err
	}
	if a > len(st) || st[a-1] == 0 {
		return 0, fmt.Errorf("glorious: active stage %d has no DPI", a)
	}
	return st[a-1], nil
}

// SetDPI changes the active stage and rewrites the stage list (X and Y equal).
func (c *CoreClient) SetDPI(dpi int) error {
	if dpi < 100 || dpi > c.model.MaxDPI {
		return fmt.Errorf("glorious: DPI %d outside 100..%d", dpi, c.model.MaxDPI)
	}
	p, err := c.Profile()
	if err != nil {
		return err
	}
	st, err := c.stages(p)
	if err != nil {
		return err
	}
	a, err := c.activeStage(p)
	if err != nil {
		return err
	}
	if a > len(st) {
		return fmt.Errorf("glorious: active stage %d of %d", a, len(st))
	}
	st[a-1] = dpi
	payload := []byte{p, byte(len(st))}
	for _, v := range st {
		hi, lo := byte(v>>8), byte(v)
		payload = append(payload, hi, lo, hi, lo)
	}
	return c.write(coreCatSensor, coreDPISet, payload)
}

// PollingRate returns the report rate in Hz.
func (c *CoreClient) PollingRate() (int, error) {
	p, err := c.Profile()
	if err != nil {
		return 0, err
	}
	d, err := c.query(coreCatSensor, corePollingGet, []byte{p, 0})
	if err != nil {
		return 0, err
	}
	sel := byteAt(d, 6)
	for hz, v := range coreRate {
		if v == sel {
			return hz, nil
		}
	}
	return 0, fmt.Errorf("glorious: unknown polling selector 0x%02x", sel)
}

// SetPollingRate sets the report rate in Hz.
func (c *CoreClient) SetPollingRate(hz int) error {
	sel, ok := coreRate[hz]
	if !ok || !containsInt(c.model.PollingRates, hz) {
		return fmt.Errorf("glorious: unsupported polling rate %d Hz", hz)
	}
	if !c.model.NewLayout {
		return c.write(coreCatSensor, corePollingSet, []byte{sel})
	}
	p, err := c.Profile()
	if err != nil {
		return err
	}
	return c.write(coreCatSensor, corePollingSetV2, []byte{p, sel})
}

// LiftOff returns the lift-off distance in mm (1 or 2).
func (c *CoreClient) LiftOff() (int, error) {
	p, err := c.Profile()
	if err != nil {
		return 0, err
	}
	d, err := c.query(coreCatSensor, coreLODGet, []byte{p, 0})
	if err != nil {
		return 0, err
	}
	for _, v := range []byte{byteAt(d, 6), byteAt(d, 7)} {
		if v == 1 || v == 2 {
			return int(v), nil
		}
	}
	return 0, fmt.Errorf("glorious: no lift-off value in reply")
}

// SetLiftOff sets the lift-off distance in mm (1 or 2).
func (c *CoreClient) SetLiftOff(mm int) error {
	if mm != 1 && mm != 2 {
		return fmt.Errorf("glorious: lift-off must be 1 or 2 mm, got %d", mm)
	}
	if !c.model.NewLayout {
		return c.write(coreCatSensor, coreLODSet, []byte{byte(mm)})
	}
	p, err := c.Profile()
	if err != nil {
		return err
	}
	return c.write(coreCatSensor, coreLODSet, []byte{p, byte(mm)})
}

func containsInt(list []int, v int) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
