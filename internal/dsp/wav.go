package dsp

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
)

// EscreverWAV grava PCM de 16 bits, mono.
func EscreverWAV(caminho string, x []float32, taxa int) error {
	dados := make([]byte, 44+2*len(x))
	copy(dados[0:], "RIFF")
	binary.LittleEndian.PutUint32(dados[4:], uint32(36+2*len(x)))
	copy(dados[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(dados[16:], 16)
	binary.LittleEndian.PutUint16(dados[20:], 1)
	binary.LittleEndian.PutUint16(dados[22:], 1)
	binary.LittleEndian.PutUint32(dados[24:], uint32(taxa))
	binary.LittleEndian.PutUint32(dados[28:], uint32(taxa*2))
	binary.LittleEndian.PutUint16(dados[32:], 2)
	binary.LittleEndian.PutUint16(dados[34:], 16)
	copy(dados[36:], "data")
	binary.LittleEndian.PutUint32(dados[40:], uint32(2*len(x)))
	for i, v := range x {
		s := math.Max(-1, math.Min(1, float64(v)))
		binary.LittleEndian.PutUint16(dados[44+2*i:], uint16(int16(math.Round(s*32767))))
	}
	return os.WriteFile(caminho, dados, 0o644)
}

// LerWAV lê PCM de 16, 24 ou 32 bits ou ponto flutuante de 32 bits. Com mais de um canal,
// devolve a média dos canais.
func LerWAV(caminho string) ([]float32, int, error) {
	b, err := os.ReadFile(caminho)
	if err != nil {
		return nil, 0, err
	}
	if len(b) < 12 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return nil, 0, errors.New("não é um arquivo WAV")
	}
	var formato, canais, bits int
	var taxa int
	var dados []byte
	for p := 12; p+8 <= len(b); {
		id := string(b[p : p+4])
		tam := int(binary.LittleEndian.Uint32(b[p+4:]))
		ini := p + 8
		fim := min(len(b), ini+tam)
		switch id {
		case "fmt ":
			if fim-ini < 16 {
				return nil, 0, errors.New("bloco fmt curto")
			}
			formato = int(binary.LittleEndian.Uint16(b[ini:]))
			canais = int(binary.LittleEndian.Uint16(b[ini+2:]))
			taxa = int(binary.LittleEndian.Uint32(b[ini+4:]))
			bits = int(binary.LittleEndian.Uint16(b[ini+14:]))
			if formato == 0xfffe && fim-ini >= 26 {
				formato = int(binary.LittleEndian.Uint16(b[ini+24:]))
			}
		case "data":
			dados = b[ini:fim]
		}
		p = ini + tam + tam%2
	}
	if canais < 1 || dados == nil {
		return nil, 0, errors.New("WAV sem formato ou sem dados")
	}
	larg := bits / 8
	quadros := len(dados) / (larg * canais)
	x := make([]float32, quadros)
	for i := 0; i < quadros; i++ {
		s := 0.0
		for c := 0; c < canais; c++ {
			o := (i*canais + c) * larg
			var v float64
			switch {
			case formato == 1 && bits == 16:
				v = float64(int16(binary.LittleEndian.Uint16(dados[o:]))) / 32768
			case formato == 1 && bits == 24:
				u := int32(dados[o]) | int32(dados[o+1])<<8 | int32(dados[o+2])<<16
				if u&0x800000 != 0 {
					u |= -1 << 24
				}
				v = float64(u) / 8388608
			case formato == 1 && bits == 32:
				v = float64(int32(binary.LittleEndian.Uint32(dados[o:]))) / 2147483648
			case formato == 3 && bits == 32:
				v = float64(math.Float32frombits(binary.LittleEndian.Uint32(dados[o:])))
			default:
				return nil, 0, fmt.Errorf("formato WAV não suportado (%d, %d bits)", formato, bits)
			}
			s += v
		}
		x[i] = float32(s / float64(canais))
	}
	return x, taxa, nil
}
