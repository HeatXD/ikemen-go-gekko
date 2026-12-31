package main

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"io"
)

type netInput struct {
	bits InputBits
	axes [6]int8
}

type netFrame [netPlayers]netInput

func (in netInput) encode() []byte {
	out := binary.LittleEndian.AppendUint16(make([]byte, 0, netInputSize), uint16(in.bits))
	for _, axis := range in.axes {
		out = append(out, byte(axis))
	}
	return out
}

func decodeNetFrame(data []byte) (frame netFrame) {
	for i := range frame {
		if len(data) < netInputSize {
			break
		}
		frame[i].bits = InputBits(binary.LittleEndian.Uint16(data))
		for j := range frame[i].axes {
			frame[i].axes[j] = int8(data[2+j])
		}
		data = data[netInputSize:]
	}
	return
}

func (f *netFrame) keys(controller int) [14]bool {
	if controller >= 0 && controller < len(sys.inputRemap) {
		if i := sys.inputRemap[controller]; i >= 0 && i < len(f) {
			return f[i].bits.BitsToKeys()
		}
	}
	return [14]bool{}
}

func (f *netFrame) analog(controller int) [6]int8 {
	if controller >= 0 && controller < len(sys.inputRemap) {
		if i := sys.inputRemap[controller]; i >= 0 && i < len(f) {
			return f[i].axes
		}
	}
	return [6]int8{}
}

func (f *netFrame) anyButton() bool {
	for i := range f {
		if f[i].bits&IB_anybutton != 0 {
			return true
		}
	}
	return false
}

func packFrames(frames []netFrame) []byte {
	var out bytes.Buffer
	w, _ := flate.NewWriter(&out, flate.BestSpeed)
	for _, frame := range frames {
		for _, in := range frame {
			w.Write(in.encode())
		}
	}
	w.Close()
	return out.Bytes()
}

func unpackFrames(data []byte) ([]netFrame, error) {
	raw, err := io.ReadAll(io.LimitReader(flate.NewReader(bytes.NewReader(data)), maxSegmentFrames*netFrameSize+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxSegmentFrames*netFrameSize {
		return nil, Error("too many frames")
	}
	frames := make([]netFrame, 0, len(raw)/netFrameSize)
	for ; len(raw) >= netFrameSize; raw = raw[netFrameSize:] {
		frames = append(frames, decodeNetFrame(raw))
	}
	return frames, nil
}

func readLocalInput(reader *InputReader, in int) (out netInput) {
	out.bits.KeysToBits(reader.LocalInput(in))
	out.axes = reader.LocalAnalogInput(in)
	return
}
