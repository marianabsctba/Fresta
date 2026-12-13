package enlace

import (
	"encoding/binary"
	"errors"
	"hash/crc32"
	"math"
)

// Formato do quadro: cabeçalho de 16 bytes protegido por 16 de paridade, depois a carga em
// palavras de Reed-Solomon entrelaçadas, tudo branqueado.
const (
	CabDados    = 16
	CabParidade = 16
	CabNoAr     = CabDados + CabParidade
	Versao      = 1
	MaxBytes    = 64 * 1024
)

var (
	ErrTamanho   = errors.New("tamanho de carga inválido")
	ErrCabecalho = errors.New("cabeçalho ilegível")
	ErrCorpo     = errors.New("corpo ilegível")
)

// Geometria divide a carga em palavras de até 191 bytes com cerca de 1/3 de paridade.
type Geometria struct{ Palavras, K, P, N, Total int }

func Geo(tamanho int) Geometria {
	palavras := max(1, (tamanho+190)/191)
	k := max(1, (tamanho+palavras-1)/palavras)
	p := min(64, max(16, int(math.Ceil(float64(k)*0.34))))
	if p%2 == 1 {
		p++
	}
	n := k + p
	return Geometria{palavras, k, p, n, palavras * n}
}

// TotalNoAr é quantos bytes vão para o meio físico para uma carga desse tamanho.
func TotalNoAr(tamanho int) int { return CabNoAr + Geo(tamanho).Total }

// Branqueamento (LFSR x^9 + x^5 + 1): evita longas repetições do mesmo símbolo.
func Branqueamento(n int) []byte {
	s := make([]byte, n)
	estado := 0x1ff
	for i := range s {
		var b byte
		for k := 0; k < 8; k++ {
			bit := ((estado >> 8) ^ (estado >> 4)) & 1
			estado = ((estado << 1) | bit) & 0x1ff
			b = b<<1 | byte(bit)
		}
		s[i] = b
	}
	return s
}

func montarCabecalho(flags byte, carga []byte) []byte {
	c := make([]byte, CabDados)
	c[0], c[1], c[2], c[3] = 'F', 'R', Versao, flags
	binary.BigEndian.PutUint32(c[4:], uint32(len(carga)))
	binary.BigEndian.PutUint32(c[8:], crc32.ChecksumIEEE(carga))
	binary.BigEndian.PutUint32(c[12:], crc32.ChecksumIEEE(c[:12]))
	return c
}

// BytesNoAr monta o quadro completo, já branqueado, na ordem em que vai para o meio físico.
func BytesNoAr(carga []byte, flags byte) ([]byte, error) {
	if len(carga) == 0 || len(carga) > MaxBytes {
		return nil, ErrTamanho
	}
	cab := Codificar(montarCabecalho(flags, carga), CabParidade)
	g := Geo(len(carga))
	palavras := make([][]byte, g.Palavras)
	for i := range palavras {
		pedaco := make([]byte, g.K)
		ini := i * g.K
		if ini < len(carga) {
			copy(pedaco, carga[ini:min(len(carga), ini+g.K)])
		}
		palavras[i] = Codificar(pedaco, g.P)
	}
	tudo := make([]byte, 0, CabNoAr+g.Total)
	tudo = append(tudo, cab...)
	for j := 0; j < g.N; j++ {
		for c := 0; c < g.Palavras; c++ {
			tudo = append(tudo, palavras[c][j])
		}
	}
	b := Branqueamento(len(tudo))
	for i := range tudo {
		tudo[i] ^= b[i]
	}
	return tudo, nil
}

// Cabecalho lido do ar.
type Cabecalho struct {
	Flags   byte
	Tamanho int
	CRC     uint32
}

// LerCabecalho recebe os CabNoAr primeiros bytes (ainda branqueados) e a confiança de cada um.
func LerCabecalho(brutos []byte, conf []float64) (Cabecalho, error) {
	if len(brutos) < CabNoAr {
		return Cabecalho{}, ErrCabecalho
	}
	b := Branqueamento(CabNoAr)
	x := make([]byte, CabNoAr)
	for i := range x {
		x[i] = brutos[i] ^ b[i]
	}
	cab, _, err := DecodificarComConfianca(x, CabParidade, conf[:CabNoAr])
	if err != nil {
		return Cabecalho{}, ErrCabecalho
	}
	tam := int(binary.BigEndian.Uint32(cab[4:]))
	if cab[0] != 'F' || cab[1] != 'R' || cab[2] != Versao ||
		binary.BigEndian.Uint32(cab[12:]) != crc32.ChecksumIEEE(cab[:12]) || tam == 0 || tam > MaxBytes {
		return Cabecalho{}, ErrCabecalho
	}
	return Cabecalho{Flags: cab[3], Tamanho: tam, CRC: binary.BigEndian.Uint32(cab[8:])}, nil
}

// LerCorpo recebe os bytes do corpo (ainda branqueados), desfaz o entrelaçamento e corrige.
// Devolve a carga e quantos bytes foram corrigidos.
func LerCorpo(brutos []byte, conf []float64, cab Cabecalho) ([]byte, int, error) {
	g := Geo(cab.Tamanho)
	if len(brutos) < g.Total {
		return nil, 0, ErrCorpo
	}
	branco := Branqueamento(CabNoAr + g.Total)[CabNoAr:]
	carga := make([]byte, g.Palavras*g.K)
	corrigidos := 0
	for c := 0; c < g.Palavras; c++ {
		palavra := make([]byte, g.N)
		cf := make([]float64, g.N)
		for j := 0; j < g.N; j++ {
			i := j*g.Palavras + c
			palavra[j] = brutos[i] ^ branco[i]
			cf[j] = conf[i]
		}
		dados, n, err := DecodificarComConfianca(palavra, g.P, cf)
		if err != nil {
			return nil, corrigidos, ErrCorpo
		}
		copy(carga[c*g.K:], dados)
		corrigidos += n
	}
	final := carga[:cab.Tamanho]
	if crc32.ChecksumIEEE(final) != cab.CRC {
		return nil, corrigidos, ErrCorpo
	}
	return final, corrigidos, nil
}
