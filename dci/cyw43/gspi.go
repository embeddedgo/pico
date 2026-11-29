// Copyright 2026 The Embedded Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cyw43

import (
	"runtime"

	"github.com/embeddedgo/pico/hal/gpio"
	"github.com/embeddedgo/pico/hal/iomux"
	"github.com/embeddedgo/pico/hal/pio"
	"github.com/embeddedgo/pico/hal/system/clock"
)

type GSPI struct {
	sm       *pio.SM
	status   uint32
	csn      gpio.Bit
	pwr      gpio.Bit
	statusEn bool
}

func NewGSPI(pioBlock int, clk, miso, mosi, csn, pwr iomux.Pin, maxFreqHz int64) *GSPI {
	sm := pio.Block(pioBlock).AllocSM()
	if sm == nil {
		return nil
	}
	sm.UsePin(clk, pio.Out)
	if miso == mosi {
		sm.UsePin(mosi, pio.OutIn) // output by dfault, for gSPI selection
	} else {
		sm.UsePin(miso, pio.In)
		sm.UsePin(mosi, pio.Out)
	}

	// Do not use fractional dividers to ensure consitent SPI clock.
	periClk := clock.PERI.Freq()
	div := uint((periClk+maxFreqHz-1)/maxFreqHz) / 2
	pioClk := periClk / int64(div)
	prog := pioProg_GSPIslowClk
	if pioClk > 20e6*2 {
		prog = pioProg_GSPIfastClk
	}

	pos, _ := sm.PIO().Load(prog, -1)
	sm.Configure(prog, pos, pos)
	sm.SetClkDiv(div, 0)
	sm.SetPinBase(miso, mosi, mosi, clk)
	sm.Exec(pio.IRQ(0, false, false, pio.Rel, 0)) // ready for new transaction
	sm.Enable()

	csn.Setup(iomux.D4mA)
	csnBit := gpio.UsePin(csn)
	csnBit.Set()
	csnBit.EnableOut()
	pwr.Setup(iomux.D4mA)
	pwrBit := gpio.UsePin(pwr)
	pwrBit.EnableOut()

	return &GSPI{sm: sm, csn: csnBit, pwr: pwrBit}
}

func wait(sm *pio.SM, clear bool) {
	irq := &sm.PIO().Periph().IRQ
	irqMask := uint32(1) << uint(sm.Num())
	for irq.LoadBits(irqMask) == 0 {
		runtime.Gosched()
	}
	if clear {
		irq.Store(irqMask)
	}
}

func start(sm *pio.SM, cmd uint32, x, y int) {
	wait(sm, true) // wait for the end of the previous transaction, clear
	sm.Exec(pio.SET(pio.PINDIRS, 1, 0))
	sm.WriteWord32(uint32(x))
	sm.WriteWord32(uint32(y))
	sm.WriteWord32(cmd)
}

func (spi *GSPI) CmdRead(cmd uint32, p []uint32) error {
	rxn := len(p)*32 - 1
	if spi.statusEn {
		rxn += 32 // read status word
	}
	sm := spi.sm
	start(sm, cmd, 31, rxn)
	sm.Read32(p)
	if spi.statusEn {
		spi.status, _ = sm.ReadWord32()
	}
	return nil
}

func (spi *GSPI) CmdWrite(cmd uint32, p []uint32) error {
	rxn := 0
	if spi.statusEn {
		rxn = 31 // read status word
	}
	sm := spi.sm
	start(sm, cmd, 31+len(p)*32, rxn)
	sm.Write32(p)
	if spi.statusEn {
		spi.status, _ = sm.ReadWord32()
	}
	return nil
}

func (spi *GSPI) EnableStatus(en bool) {
	spi.statusEn = en
}

func (spi *GSPI) LastStatus() uint32 {
	return spi.status
}

func (spi *GSPI) SetCSn(high bool) {
	if high {
		wait(spi.sm, false) // wait for the end of the last transaction
		spi.csn.Set()
	} else {
		spi.csn.Clear()
	}
}

func (spi *GSPI) SetPwr(on bool) {
	if on {
		spi.pwr.Set()
	} else {
		wait(spi.sm, false) // wait for the end of the last transaction
		spi.pwr.Clear()
	}
}
