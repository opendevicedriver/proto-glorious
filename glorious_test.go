package glorious

import (
	"bytes"
	"testing"
)

// fakeCore answers Core requests like a Model O Wireless behind its receiver.
type fakeCore struct {
	last    []byte
	stages  []int
	active  byte
	rate    byte
	lod     byte
	asleep  bool
	written [][]byte
}

func (f *fakeCore) SendFeatureReport(r []byte) error {
	f.last = append([]byte(nil), r...)
	cat, op := r[5], r[6]
	switch {
	case cat == coreCatSensor && op == coreDPISet:
		n := int(r[8])
		f.stages = f.stages[:0]
		for i := 0; i < n; i++ {
			f.stages = append(f.stages, int(r[9+4*i])<<8|int(r[10+4*i]))
		}
		f.written = append(f.written, f.last)
	case cat == coreCatSensor && op == corePollingSet:
		f.rate = r[7]
	case cat == coreCatSensor && op == coreLODSet:
		f.lod = r[7]
	}
	return nil
}

func (f *fakeCore) GetFeatureReport(buf []byte) (int, error) {
	r := make([]byte, coreReportLen)
	r[1] = coreOK
	if f.asleep {
		r[1] = coreNoDevice
	}
	r[6] = f.last[6]
	p := r[7:]
	if f.last[5] == coreCatSystem {
		switch f.last[6] {
		case coreFirmware:
			copy(p, []byte{0, 3, 8, 1})
		case coreBattery:
			copy(p, []byte{1, 64})
		case coreProfileGet:
			p[0] = 1
		}
		return copy(buf, r), nil
	}
	switch f.last[6] {
	case coreDPIGet:
		p[0], p[1] = 1, byte(len(f.stages))
		for i, v := range f.stages {
			copy(p[2+4*i:], []byte{byte(v >> 8), byte(v), byte(v >> 8), byte(v)})
		}
	case coreActiveDPIGet:
		p[0], p[1] = 1, f.active
	case corePollingGet:
		p[0] = f.rate
	case coreLODGet:
		p[0] = f.lod
	}
	return copy(buf, r), nil
}

func TestCoreClient(t *testing.T) {
	f := &fakeCore{stages: []int{400, 800, 1600}, active: 2, rate: 0x01, lod: 1}
	c := NewCoreClient(f, Models[ID{0x258A, 0x2022}])
	c.Delay = 0

	if fw, err := c.Firmware(); err != nil || fw != "0.3.8.1" {
		t.Fatalf("firmware %q %v", fw, err)
	}
	if p, ch, err := c.Battery(); err != nil || p != 64 || !ch {
		t.Errorf("battery %d %v %v", p, ch, err)
	}
	if dpi, err := c.DPI(); err != nil || dpi != 800 {
		t.Fatalf("DPI %d %v", dpi, err)
	}
	if err := c.SetDPI(1200); err != nil {
		t.Fatal(err)
	}
	if want := []int{400, 1200, 1600}; len(f.stages) != 3 || f.stages[1] != 1200 || f.stages[0] != 400 {
		t.Errorf("stages %v, want %v", f.stages, want)
	}
	if hz, err := c.PollingRate(); err != nil || hz != 1000 {
		t.Errorf("rate %d %v", hz, err)
	}
	if err := c.SetPollingRate(500); err != nil || f.rate != 0x02 {
		t.Errorf("set rate: %v %#x", err, f.rate)
	}
	if err := c.SetPollingRate(8000); err == nil {
		t.Error("8000 Hz accepted on a 1K mouse")
	}
	if err := c.SetLiftOff(2); err != nil || f.lod != 2 {
		t.Errorf("set LOD: %v %d", err, f.lod)
	}
	f.asleep = true
	if _, err := c.Firmware(); err != ErrNoReply {
		t.Errorf("asleep: %v", err)
	}
}

func TestEncodeCore(t *testing.T) {
	b, _ := EncodeCore(coreTargetMouse, coreCatSensor, coreDPIGet, []byte{1, 0})
	if len(b) != 65 || !bytes.Equal(b[:9], []byte{0, 0, 0, 2, 2, 1, 0x81, 1, 0}) {
		t.Errorf("% x", b[:9])
	}
}

// fakeSW emulates a wired Model O: command report 5 and a 131-byte config block on report 4.
type fakeSW struct {
	cmd    byte
	config []byte
}

func (f *fakeSW) SendFeatureReport(r []byte) error {
	switch r[0] {
	case swReportCmd:
		f.cmd = r[1]
	case swReportConfig:
		copy(f.config, r[:len(f.config)])
	}
	return nil
}

func (f *fakeSW) GetFeatureReport(buf []byte) (int, error) {
	switch buf[0] {
	case swReportCmd:
		r := []byte{5, f.cmd, 0, 0, 0, 0}
		switch f.cmd {
		case swCmdProfile:
			r[2] = 1
		case swCmdFirmware:
			copy(r[2:], "V103")
		}
		return copy(buf, r), nil
	case swReportConfig:
		return copy(buf, f.config), nil
	}
	return 0, nil
}

func TestSinowealth(t *testing.T) {
	cfg := make([]byte, 131)
	cfg[0], cfg[1] = 4, 0x11
	cfg[swOffSensor] = 0x06                    // PMW3360
	cfg[swOffRate] = 0x04                      // 1000 Hz
	cfg[swOffDPICount] = 0x2<<4 | 3            // 3 stages, second enabled one active
	cfg[swOffDisabled] = 0b0000_0010           // slot 1 disabled
	copy(cfg[swOffDPIs:], []byte{3, 7, 7, 15}) // 400, (800 disabled), 800, 1600
	cfg[swOffLOD] = 1
	f := &fakeSW{config: cfg}

	c := NewSinowealthClient(f, false)
	if fw, err := c.Firmware(); err != nil || fw != "V103" {
		t.Fatalf("firmware %q %v", fw, err)
	}
	conf, err := c.ReadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if dpi, err := conf.DPI(); err != nil || dpi != 800 {
		t.Fatalf("DPI %d %v (want slot 2)", dpi, err)
	}
	if hz, _ := conf.PollingRate(); hz != 1000 {
		t.Errorf("rate %d", hz)
	}
	if mm, ok := conf.LiftOff(); !ok || mm != 2 {
		t.Errorf("LOD %d %v", mm, ok)
	}
	if err := conf.SetDPI(3200, 12000); err != nil {
		t.Fatal(err)
	}
	if err := conf.SetPollingRate(500); err != nil {
		t.Fatal(err)
	}
	if err := c.WriteConfig(conf); err != nil {
		t.Fatal(err)
	}
	if f.config[swOffDPIs+2] != 31 || f.config[swOffRate]&0x0F != 3 || f.config[swOffConfigWrite] != 131-8 {
		t.Errorf("written block: dpi raw %d rate %d size byte %d", f.config[swOffDPIs+2], f.config[swOffRate], f.config[swOffConfigWrite])
	}
	if err := conf.SetDPI(3250, 12000); err == nil {
		t.Error("non-100 step accepted")
	}
}
