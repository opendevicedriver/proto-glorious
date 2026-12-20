package glorious

import (
	"fmt"
)

// SinoWealth wired protocol (Model O / O-, Model O Eternal).
//
// Commands go out as feature report 5 (6 bytes): [5, command, args...].
// The whole configuration block (123..167 bytes) is read with feature report 4
// (6 on "long" firmware) after sending the matching GET_CONFIG command, edited,
// and written back whole as the same report.
const (
	swReportCmd        = 0x05
	swReportConfig     = 0x04
	swReportConfigLong = 0x06
	swCmdLen           = 6
	swConfigBufLen     = 520
	swConfigSizeMin    = 123

	swCmdFirmware = 0x01
	swCmdProfile  = 0x02
)

// Config block offsets.
const (
	swOffConfigWrite = 3
	swOffSensor      = 9
	swOffRate        = 10 // low nibble: rate, high nibble: flags
	swOffDPICount    = 11 // low nibble: count, high nibble: active slot (1-based, enabled slots only)
	swOffDisabled    = 12 // bit set: slot disabled
	swOffDPIs        = 13 // 8 bytes, or 8 x/y pairs when flag 0x8 is set
	swOffLOD         = 129
	swFlagXY         = 0x8
)

// Sensors that store DPI as value/100 - 1 (the others store value/100).
var swMinusOne = map[byte]bool{0x06: true, 0x0E: true, 0x0B: true} // PMW3360, PMW3327, PAW3325

var swRate = map[byte]int{1: 125, 2: 250, 3: 500, 4: 1000}

// SinowealthClient talks to a wired SinoWealth Glorious mouse.
type SinowealthClient struct {
	t    Transport
	long bool // config uses report 6 instead of 4
}

// NewSinowealthClient wraps an open interface. long selects report 6 for the config block;
// it is true when the device descriptor has a feature report 6.
func NewSinowealthClient(t Transport, long bool) *SinowealthClient {
	return &SinowealthClient{t: t, long: long}
}

func (c *SinowealthClient) command(cmd byte, args ...byte) ([]byte, error) {
	b := make([]byte, swCmdLen)
	b[0], b[1] = swReportCmd, cmd
	copy(b[2:], args)
	if err := c.t.SendFeatureReport(b); err != nil {
		return nil, err
	}
	r := make([]byte, swCmdLen)
	r[0] = swReportCmd
	n, err := c.t.GetFeatureReport(r)
	if err != nil {
		return nil, err
	}
	if n < swCmdLen {
		return nil, errShort
	}
	return r, nil
}

// Firmware returns the four firmware version bytes as text.
func (c *SinowealthClient) Firmware() (string, error) {
	r, err := c.command(swCmdFirmware)
	if err != nil {
		return "", err
	}
	v := r[2:6]
	if v[0] >= 0x20 && v[0] < 0x7F { // printable, e.g. "V103"
		return string(v), nil
	}
	return fmt.Sprintf("%d.%d.%d.%d", v[0], v[1], v[2], v[3]), nil
}

// Profile returns the active profile index (0-based).
func (c *SinowealthClient) Profile() (int, error) {
	r, err := c.command(swCmdProfile)
	if err != nil {
		return 0, err
	}
	if r[2] < 1 || r[2] > 3 {
		return 0, fmt.Errorf("glorious: bad profile %d", r[2])
	}
	return int(r[2]) - 1, nil
}

// Config is a raw configuration block of one profile.
type Config struct {
	profile int
	data    []byte // as read, including report ID, command and the full 520-byte buffer
	size    int    // bytes the mouse returned
}

func configCommand(profile int) byte { return byte(0x11 + 0x10*profile) }

// ReadConfig reads the configuration block of the active profile.
func (c *SinowealthClient) ReadConfig() (*Config, error) {
	profile, err := c.Profile()
	if err != nil {
		return nil, err
	}
	if _, err := c.command(configCommand(profile)); err != nil {
		return nil, err
	}
	buf := make([]byte, swConfigBufLen)
	buf[0] = c.reportID()
	n, err := c.t.GetFeatureReport(buf)
	if err != nil {
		return nil, err
	}
	if n < swConfigSizeMin {
		return nil, fmt.Errorf("glorious: config block of %d bytes, want at least %d", n, swConfigSizeMin)
	}
	return &Config{profile: profile, data: buf, size: n}, nil
}

func (c *SinowealthClient) reportID() byte {
	if c.long {
		return swReportConfigLong
	}
	return swReportConfig
}

// WriteConfig writes a configuration block back.
func (c *SinowealthClient) WriteConfig(cfg *Config) error {
	b := append([]byte(nil), cfg.data...)
	b[0] = c.reportID()
	b[1] = configCommand(cfg.profile)
	b[swOffConfigWrite] = byte(cfg.size - 8)
	return c.t.SendFeatureReport(b)
}

func (cfg *Config) sensor() byte { return cfg.data[swOffSensor] }

func (cfg *Config) rawToDPI(raw byte) int {
	if swMinusOne[cfg.sensor()] {
		return (int(raw) + 1) * 100
	}
	return int(raw) * 100
}

func (cfg *Config) dpiToRaw(dpi int) byte {
	r := dpi / 100
	if swMinusOne[cfg.sensor()] {
		r--
	}
	return byte(r)
}

// activeSlot maps the active index (1-based over enabled slots) to a slot number.
func (cfg *Config) activeSlot() (int, error) {
	active := int(cfg.data[swOffDPICount] >> 4)
	disabled := cfg.data[swOffDisabled]
	n := 0
	for slot := 0; slot < 8; slot++ {
		if disabled&(1<<slot) != 0 {
			continue
		}
		n++
		if n == active {
			return slot, nil
		}
	}
	return 0, fmt.Errorf("glorious: active DPI index %d not found", active)
}

func (cfg *Config) xy() bool { return cfg.data[swOffRate]>>4&swFlagXY != 0 }

// DPI returns the DPI of the active slot (X axis).
func (cfg *Config) DPI() (int, error) {
	slot, err := cfg.activeSlot()
	if err != nil {
		return 0, err
	}
	if cfg.xy() {
		return cfg.rawToDPI(cfg.data[swOffDPIs+2*slot]), nil
	}
	return cfg.rawToDPI(cfg.data[swOffDPIs+slot]), nil
}

// SetDPI changes the DPI of the active slot. DPI is stored in steps of 100.
func (cfg *Config) SetDPI(dpi, max int) error {
	if dpi < 100 || dpi > max || dpi%100 != 0 {
		return fmt.Errorf("glorious: DPI %d must be 100..%d in steps of 100", dpi, max)
	}
	slot, err := cfg.activeSlot()
	if err != nil {
		return err
	}
	raw := cfg.dpiToRaw(dpi)
	if cfg.xy() {
		cfg.data[swOffDPIs+2*slot] = raw
		cfg.data[swOffDPIs+2*slot+1] = raw
	} else {
		cfg.data[swOffDPIs+slot] = raw
	}
	return nil
}

// PollingRate returns the report rate in Hz.
func (cfg *Config) PollingRate() (int, error) {
	if hz, ok := swRate[cfg.data[swOffRate]&0x0F]; ok {
		return hz, nil
	}
	return 0, fmt.Errorf("glorious: unknown rate code %d", cfg.data[swOffRate]&0x0F)
}

// SetPollingRate sets the report rate (125, 250, 500 or 1000 Hz).
func (cfg *Config) SetPollingRate(hz int) error {
	for code, v := range swRate {
		if v == hz {
			cfg.data[swOffRate] = cfg.data[swOffRate]&0xF0 | code
			return nil
		}
	}
	return fmt.Errorf("glorious: unsupported polling rate %d Hz", hz)
}

// LiftOff returns 2 or 3 mm when the block carries it (long blocks with byte 129 = 1 or 2).
func (cfg *Config) LiftOff() (int, bool) {
	if cfg.size <= swOffLOD {
		return 0, false
	}
	switch cfg.data[swOffLOD] {
	case 1:
		return 2, true
	case 2:
		return 3, true
	}
	return 0, false
}

// SetLiftOff sets 2 or 3 mm; only valid when LiftOff reports a value.
func (cfg *Config) SetLiftOff(mm int) error {
	if _, ok := cfg.LiftOff(); !ok {
		return fmt.Errorf("glorious: lift-off is not stored in this config block")
	}
	switch mm {
	case 2:
		cfg.data[swOffLOD] = 1
	case 3:
		cfg.data[swOffLOD] = 2
	default:
		return fmt.Errorf("glorious: lift-off must be 2 or 3 mm, got %d", mm)
	}
	return nil
}
