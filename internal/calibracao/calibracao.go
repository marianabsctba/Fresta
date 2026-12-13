// Package calibracao compara capturas reais (microfone e câmera do celular) com a simulação.
package calibracao

import (
	"bytes"
	"fmt"
	"math/rand/v2"

	"fresta/internal/acustico"
	"fresta/internal/enlace"
	"fresta/internal/optico"
)

// Tamanhos da carga de calibração, os mesmos da bancada.
const (
	TamanhoSom  = 256
	TamanhoTela = 64
)

// Carga devolve a carga conhecida de uma semente: transmissor e receptor geram a mesma.
func Carga(semente uint64, tamanho int) []byte {
	r := rand.New(rand.NewPCG(semente, 0xca11b))
	b := make([]byte, tamanho)
	for i := range b {
		b[i] = byte(r.IntN(256))
	}
	return b
}

// Resultado de uma medida real.
type Resultado struct {
	Sucesso bool    `json:"sucesso"`
	Etapa   string  `json:"etapa"`
	Erro    float64 `json:"erro"` // som: erro de símbolo; tela: erro de byte (antes da correção)
	Detalhe string  `json:"detalhe"`
}

// ReceberSom decodifica as amostras do microfone e compara com a carga da semente.
func ReceberSom(x []float32, taxa float64, modo string, semente uint64) Resultado {
	carga := Carga(semente, TamanhoSom)
	res := acustico.Receber(x, taxa, nil)
	r := Resultado{Etapa: res.Etapa, Erro: 1}
	m := acustico.Modos[modo]
	if res.Modo == modo && len(res.Nibbles) > 0 {
		ar, _ := enlace.BytesNoAr(carga, 0)
		env := acustico.Nibbles(ar, m.Grupos)
		erros, lidos := 0, min(len(env), len(res.Nibbles))
		for i := 0; i < lidos; i++ {
			if env[i] != res.Nibbles[i] {
				erros++
			}
		}
		if lidos > 0 {
			r.Erro = float64(erros) / float64(lidos)
		}
	}
	r.Sucesso = res.Etapa == "ok" && bytes.Equal(res.Carga, carga)
	r.Detalhe = fmt.Sprintf("%.1f s de áudio a %.0f Hz; correlação da varredura %.2f", float64(len(x))/taxa, taxa, res.Correlacao)
	if res.Sincronizou && res.Modo != modo {
		r.Detalhe += fmt.Sprintf("; sincronizou no modo %s, não no %s", res.Modo, modo)
	}
	return r
}

// ExposicaoSuposta: o navegador não informa a exposição; 1/60 s é típico em ambiente interno.
const ExposicaoSuposta = 1.0 / 60

// CompararTela roda o receptor nos quadros já endireitados e compara com a carga da semente.
func CompararTela(m optico.Modo, qs []optico.QuadroCamera, exp float64, semente uint64, detalhe string) Resultado {
	carga := Carga(semente, TamanhoTela)
	r := Resultado{Etapa: "sem_sincronia", Erro: 1, Detalhe: detalhe}
	if len(qs) == 0 {
		return r
	}
	res := optico.Receber(m, qs, exp)
	r.Etapa = res.Etapa
	if ar, _ := enlace.BytesNoAr(carga, 0); len(res.Brutos) > 0 {
		vistos, erros := 0, 0
		for i := 0; i < min(len(ar), len(res.Brutos)); i++ {
			if res.Lidos[i] {
				vistos++
				if res.Brutos[i] != ar[i] {
					erros++
				}
			}
		}
		if vistos > 0 {
			r.Erro = float64(erros) / float64(vistos)
		}
	}
	r.Sucesso = res.Etapa == "ok" && bytes.Equal(res.Carga, carga)
	return r
}
