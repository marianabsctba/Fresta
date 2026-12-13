package bancada

import (
	"encoding/csv"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"fresta/internal/acustico"
	"fresta/internal/defesa"
	"fresta/internal/sala"
)

func num(v float64, casas int) string {
	return strings.Replace(strconv.FormatFloat(v, 'f', casas, 64), ".", ",", 1)
}

func pct(v float64) string { return num(100*v, 0) + "%" }

// EscreverCSV grava todos os ensaios, um por linha.
func EscreverCSV(caminho string, ms []Medida) error {
	f, err := os.Create(caminho)
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	w.Write([]string{"experimento", "modo", "ambiente", "distancia_m", "controle", "semente", "ppm", "sucesso", "etapa", "ser", "goodput_Bps"})
	for _, m := range ms {
		w.Write([]string{
			m.Exp, m.Modo, m.Ambiente, strconv.FormatFloat(m.Distancia, 'f', -1, 64), m.Controle,
			strconv.FormatUint(m.Cenario.Semente, 10), strconv.FormatFloat(m.Cenario.PPM, 'f', 1, 64),
			strconv.FormatBool(m.Sucesso), m.Etapa, strconv.FormatFloat(m.SER, 'f', 5, 64),
			strconv.FormatFloat(m.Goodput, 'f', 2, 64),
		})
	}
	w.Flush()
	return w.Error()
}

// EscreverCSVDeteccao grava as pontuações do detector.
func EscreverCSVDeteccao(caminho string, ds []Deteccao) error {
	f, err := os.Create(caminho)
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	w.Write([]string{"fonte", "malicioso", "pont_ultrassom", "pont_tonal"})
	for _, d := range ds {
		w.Write([]string{d.Fonte, strconv.FormatBool(d.Malicioso),
			strconv.FormatFloat(d.Ultrassom, 'f', 4, 64), strconv.FormatFloat(d.Tonal, 'f', 2, 64)})
	}
	w.Flush()
	return w.Error()
}

type linha struct {
	amb      string
	d        float64
	controle string
}

type agregado struct {
	ok, total int
	ser, good float64
}

func (a agregado) taxa() float64 {
	if a.total == 0 {
		return 0
	}
	return float64(a.ok) / float64(a.total)
}

func (a agregado) celula() string {
	if a.total == 0 {
		return "n/d"
	}
	n := float64(a.total)
	return fmt.Sprintf("%s · %s B/s · SER %s%%", pct(a.taxa()), num(a.good/n, 0), num(100*a.ser/n, 1))
}

func agregar(ms []Medida) (map[string][]linha, map[string]map[linha]map[string]*agregado) {
	ordem := map[string][]linha{}
	dados := map[string]map[linha]map[string]*agregado{}
	for _, m := range ms {
		l := linha{m.Ambiente, m.Distancia, m.Controle}
		if dados[m.Exp] == nil {
			dados[m.Exp] = map[linha]map[string]*agregado{}
		}
		if dados[m.Exp][l] == nil {
			dados[m.Exp][l] = map[string]*agregado{}
			ordem[m.Exp] = append(ordem[m.Exp], l)
		}
		a := dados[m.Exp][l][m.Modo]
		if a == nil {
			a = &agregado{}
			dados[m.Exp][l][m.Modo] = a
		}
		a.total++
		if m.Sucesso {
			a.ok++
		}
		a.ser += m.SER
		a.good += m.Goodput
	}
	return ordem, dados
}

// limiar escolhe o valor que deixa no máximo 5% dos sons legítimos acima dele.
func limiar(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := append([]float64(nil), v...)
	sort.Sort(sort.Reverse(sort.Float64Slice(s)))
	return s[int(0.05*float64(len(s)))]
}

// auc pela estatística de Mann-Whitney.
func auc(pos, neg []float64) float64 {
	if len(pos) == 0 || len(neg) == 0 {
		return 0
	}
	s := 0.0
	for _, p := range pos {
		for _, n := range neg {
			switch {
			case p > n:
				s++
			case p == n:
				s += 0.5
			}
		}
	}
	return s / float64(len(pos)*len(neg))
}

// Relatorio monta o relatório em Markdown.
func Relatorio(ms []Medida, ds []Deteccao, n int, duracao time.Duration) string {
	var b strings.Builder
	p := func(f string, a ...any) { fmt.Fprintf(&b, f, a...) }
	ordem, dados := agregar(ms)
	ref := sala.Padrao()

	p("# Fresta: relatório da bancada acústica\n\n")
	p("Gerado em %s, %d repetições por condição, %d ensaios de canal e %d de detecção, em %s.\n\n",
		time.Now().Format("02/01/2006 15:04"), n, len(ms), len(ds), duracao.Round(time.Second))
	p("**Isto é simulação.** Os números dependem do modelo físico abaixo e servem para comparar controles entre si; ")
	p("os valores absolutos precisam ser confirmados com gravações reais (`fresta gerar` e `fresta receber`).\n\n")

	p("## Cenário de referência\n\n")
	p("| Parâmetro | Valor |\n|---|---|\n")
	p("| Carga por ensaio | %d bytes aleatórios |\n", TamanhoCarga)
	p("| Nível do sinal | %s dB SPL RMS a 1 m (alto-falante plano equivalente) |\n", num(ref.NivelDB, 0))
	p("| Alto-falante | %s: plano até %s kHz, cai %s dB/oitava acima |\n", ref.Alto.Nome, num(ref.Alto.Corte/1000, 0), num(ref.Alto.Queda, 0))
	p("| Microfone do receptor | %s: plano até %s kHz, cai %s dB/oitava, ruído próprio %s dB SPL |\n",
		ref.Mic.Nome, num(ref.Mic.Corte/1000, 0), num(ref.Mic.Queda, 0), num(ref.Mic.RuidoProprioDB, 0))
	p("| Amostragem | %s kHz nos dois lados, relógio do receptor com ±80 ppm sorteados |\n", num(ref.TaxaTx/1000, 0))
	p("| Absorção do ar | 0,005·(f/1 kHz)^1,5 dB/m (%s dB/m a 19 kHz) |\n", num(sala.AbsorcaoAr(19000), 2))
	for _, a := range sala.Ambientes {
		p("| Ambiente %s | ruído %s dB SPL, RT60 %s s |\n", a.Nome, num(a.NivelDB, 0), num(a.RT60, 2))
	}
	p("\nCada célula: **taxa de sucesso** (carga íntegra, CRC conferido) · vazão média de carga · ")
	p("SER (taxa de erro de símbolo antes da correção, só nos símbolos lidos).\n\n")
	p("Modos: ")
	for i, id := range acustico.OrdemModos {
		m := acustico.Modos[id]
		if i > 0 {
			p("; ")
		}
		p("**%s** (%s a %s kHz, %d tons por símbolo)", m.Nome, num(m.F0/1000, 1), num(m.Topo()/1000, 1), m.Grupos)
	}
	p(".\n\n")

	alc := func(exp, amb, controle, modo string) string {
		return textoAlcance(alcance(dados[exp], amb, controle, modo))
	}
	cabecalhoModos := func(primeira string) {
		p("| %s |", primeira)
		for _, id := range acustico.OrdemModos {
			p(" %s |", acustico.Modos[id].Nome)
		}
		p("\n|---|")
		for range acustico.OrdemModos {
			p("---|")
		}
		p("\n")
	}
	p("**Alcance** é a maior distância medida em que o canal teve pelo menos %s de sucesso. ", pct(LimiarAlcance))
	p("Os controles são comparados com a linha de base do escritório, com as mesmas salas e os mesmos ruídos sorteados (desenho pareado).\n\n")

	for _, e := range Experimentos {
		if len(ordem[e.ID]) == 0 {
			continue
		}
		p("## %s\n\n*%s*\n\n", e.Titulo, e.Pergunta)
		if e.ID == "linha_de_base" {
			cabecalhoModos("Ambiente: alcance")
			for _, a := range sala.Ambientes {
				if dados[e.ID][linha{a.Nome, Distancias[0], "nenhum"}] == nil {
					continue
				}
				p("| %s |", a.Nome)
				for _, id := range acustico.OrdemModos {
					p(" %s |", alc(e.ID, a.Nome, "nenhum", id))
				}
				p("\n")
			}
			p("\nDetalhe por distância:\n\n")
			p("| Ambiente | Distância |")
			for _, id := range acustico.OrdemModos {
				p(" %s |", acustico.Modos[id].Nome)
			}
			p("\n|---|---|")
			for range acustico.OrdemModos {
				p("---|")
			}
			p("\n")
			for _, l := range ordem[e.ID] {
				p("| %s | %s m |", l.amb, num(l.d, 2))
				for _, id := range acustico.OrdemModos {
					a := dados[e.ID][l][id]
					if a == nil {
						a = &agregado{}
					}
					p(" %s |", a.celula())
				}
				p("\n")
			}
			p("\n")
			continue
		}
		esc := sala.Escritorio.Nome
		cabecalhoModos("Controle (escritório): alcance · sucesso a 1 m")
		celula := func(exp, controle, modo string) string {
			s := alc(exp, esc, controle, modo)
			if a := dados[exp][linha{esc, 1, controle}][modo]; a != nil {
				s += " · " + pct(a.taxa())
			}
			return s
		}
		p("| nenhum (linha de base) |")
		for _, id := range acustico.OrdemModos {
			p(" %s |", celula("linha_de_base", "nenhum", id))
		}
		p("\n")
		var controles []string
		vistos := map[string]bool{}
		for _, l := range ordem[e.ID] {
			if !vistos[l.controle] {
				vistos[l.controle] = true
				controles = append(controles, l.controle)
			}
		}
		for _, c := range controles {
			p("| %s |", c)
			for _, id := range acustico.OrdemModos {
				p(" %s |", celula(e.ID, c, id))
			}
			p("\n")
		}
		p("\n")
	}

	// Detector.
	var tU, tT float64
	if len(ds) > 0 {
		var benU, benT []float64
		for _, d := range ds {
			if !d.Malicioso {
				benU = append(benU, d.Ultrassom)
				benT = append(benT, d.Tonal)
			}
		}
		tU, tT = limiar(benU), limiar(benT)
		p("## Detector acústico\n\n")
		p("*Um microfone de medição a 1 m do computador consegue apontar o canal sem disparar com o uso normal?*\n\n")
		p("Duas pontuações, cada uma com limiar escolhido para no máximo 5%% de alarmes nos sons legítimos: ")
		p("**ultrassom** (fração de quadros com tom saliente entre 17 e 21,5 kHz, limiar %s) e ", num(tU, 2))
		p("**tonal** (trilhas tonais curtas por segundo entre 300 Hz e 12 kHz, limiar %s). ", num(tT, 1))
		p("Alarme quando qualquer uma passa do limiar.\n\n")
		p("| Fonte | Tipo | Pont. ultrassom (média) | Pont. tonal (média) | Alarmes |\n|---|---|---|---|---|\n")
		nomes := map[string]string{}
		for _, bn := range defesa.Benignos {
			nomes[bn.ID] = bn.Nome
		}
		for _, id := range acustico.OrdemModos {
			nomes[id] = "canal: " + acustico.Modos[id].Nome
		}
		var fontes []string
		vistos := map[string]bool{}
		for _, d := range ds {
			if !vistos[d.Fonte] {
				vistos[d.Fonte] = true
				fontes = append(fontes, d.Fonte)
			}
		}
		for _, f := range fontes {
			var su, st float64
			var alarmes, tot int
			mal := false
			for _, d := range ds {
				if d.Fonte != f {
					continue
				}
				mal = d.Malicioso
				su += d.Ultrassom
				st += d.Tonal
				tot++
				if d.Ultrassom > tU || d.Tonal > tT {
					alarmes++
				}
			}
			tipo := "legítimo"
			if mal {
				tipo = "**canal**"
			}
			p("| %s | %s | %s | %s | %s |\n", nomes[f], tipo, num(su/float64(tot), 2), num(st/float64(tot), 1), pct(float64(alarmes)/float64(tot)))
		}
		p("\nSeparação de cada modo contra todos os sons legítimos (AUC, 1 = separa perfeitamente, 0,5 = sorteio):\n\n")
		p("| Modo | AUC ultrassom | AUC tonal |\n|---|---|---|\n")
		for _, id := range acustico.OrdemModos {
			var pu, pt []float64
			for _, d := range ds {
				if d.Fonte == id {
					pu = append(pu, d.Ultrassom)
					pt = append(pt, d.Tonal)
				}
			}
			p("| %s | %s | %s |\n", acustico.Modos[id].Nome, num(auc(pu, benU), 3), num(auc(pt, benT), 3))
		}
		p("\n")
	}

	// Matriz canal x controle.
	p("## Matriz canal × controle\n\n")
	p("Escritório. Cada célula é o **alcance** do canal com o controle ligado (menor é melhor para a defesa); ")
	p("na coluna do detector, a taxa de alarme com o microfone de medição a 1 m.\n\n")
	type coluna struct{ titulo, exp, controle string }
	cols := []coluna{
		{"Sem controle", "linha_de_base", "nenhum"},
		{"Passa-baixa 16 kHz", "filtro_saida", "passa-baixa 16 kHz"},
		{"Jamming 60 dB", "interferencia", "60 dB SPL"},
		{"Mascaramento 55 dB", "mascaramento", "55 dB SPL"},
		{"Volume -20 dB", "limite_volume", "-20 dB"},
	}
	p("| Canal |")
	for _, c := range cols {
		p(" %s |", c.titulo)
	}
	p(" Detector |\n|---|")
	for range cols {
		p("---|")
	}
	p("---|\n")
	for _, id := range acustico.OrdemModos {
		p("| %s |", acustico.Modos[id].Nome)
		for _, c := range cols {
			if dados[c.exp] == nil {
				p(" n/d |")
				continue
			}
			p(" %s |", alc(c.exp, sala.Escritorio.Nome, c.controle, id))
		}
		alarmes, tot := 0, 0
		for _, d := range ds {
			if d.Fonte == id {
				tot++
				if d.Ultrassom > tU || d.Tonal > tT {
					alarmes++
				}
			}
		}
		if tot > 0 {
			p(" %s |\n", pct(float64(alarmes)/float64(tot)))
		} else {
			p(" n/d |\n")
		}
	}
	p("\n")
	return b.String()
}

// alcance devolve a maior distância com sucesso >= LimiarAlcance, se a menor distância medida
// já falhou devolve 0, e diz se a maior distância medida ainda passou (alcance pode ser maior).
func alcance(dados map[linha]map[string]*agregado, amb, controle, modo string) (d float64, noTeto, temDados bool) {
	var ds []float64
	for l, m := range dados {
		if l.amb == amb && l.controle == controle && m[modo] != nil {
			ds = append(ds, l.d)
		}
	}
	if len(ds) == 0 {
		return 0, false, false
	}
	sort.Float64s(ds)
	for _, x := range ds {
		if dados[linha{amb, x, controle}][modo].taxa() >= LimiarAlcance {
			d = x
		}
	}
	return d, d == ds[len(ds)-1], true
}

func textoAlcance(d float64, noTeto, temDados bool) string {
	switch {
	case !temDados:
		return "n/d"
	case d == 0:
		return "< " + num(Distancias[0], 2) + " m"
	case noTeto:
		return "≥ " + num(d, 2) + " m"
	}
	return num(d, 2) + " m"
}
