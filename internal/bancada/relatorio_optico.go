package bancada

import (
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"fresta/internal/optico"
)

// EscreverCSVOptico grava todos os ensaios ópticos.
func EscreverCSVOptico(caminho string, ms []MedidaOptica) error {
	f, err := os.Create(caminho)
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	w.Write([]string{"experimento", "modo", "delta", "condicao", "camera", "distancia_m", "angulo_graus", "lux", "filtro_privacidade",
		"conteudo", "compressao", "semente", "sucesso", "etapa", "erro_byte", "goodput_Bps", "duracao_s"})
	ff := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	for _, m := range ms {
		c := m.Cena
		w.Write([]string{m.Exp, m.Modo.ID, ff(m.Modo.Delta), m.Linha, c.Camera.Nome, ff(c.Distancia), ff(c.Angulo), ff(c.Lux),
			strconv.FormatBool(c.FiltroPrivacidade), c.Conteudo, ff(c.Compressao), strconv.FormatUint(c.Semente, 10),
			strconv.FormatBool(m.Sucesso), m.Etapa, strconv.FormatFloat(m.ErroByte, 'f', 4, 64),
			strconv.FormatFloat(m.Goodput, 'f', 2, 64), strconv.FormatFloat(m.Duracao, 'f', 2, 64)})
	}
	w.Flush()
	return w.Error()
}

// EscreverCSVDeteccaoTela grava as pontuações do detector de saída de vídeo.
func EscreverCSVDeteccaoTela(caminho string, ds []DeteccaoTela) error {
	f, err := os.Create(caminho)
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	w.Write([]string{"fonte", "malicioso", "pont_cintilacao", "pont_padrao"})
	for _, d := range ds {
		w.Write([]string{d.Fonte, strconv.FormatBool(d.Malicioso),
			strconv.FormatFloat(d.Cintilacao, 'f', 2, 64), strconv.FormatFloat(d.Padrao, 'f', 2, 64)})
	}
	w.Flush()
	return w.Error()
}

type agregadoOptico struct {
	ok, total  int
	erro, good float64
	delta      float64
}

func (a *agregadoOptico) taxa() float64 {
	if a == nil || a.total == 0 {
		return 0
	}
	return float64(a.ok) / float64(a.total)
}

func (a *agregadoOptico) celula() string {
	if a == nil || a.total == 0 {
		return "n/d"
	}
	n := float64(a.total)
	return fmt.Sprintf("%s · %s B/s · erro %s%%", pct(a.taxa()), num(a.good/n, 1), num(100*a.erro/n, 1))
}

func indiceTexto(ind float64) string {
	switch {
	case math.IsInf(ind, 1):
		return "visível"
	case ind >= 1:
		return "perceptível (" + num(ind, 1) + ")"
	case ind >= 0.5:
		return "no limiar (" + num(ind, 2) + ")"
	}
	return "imperceptível (" + num(ind, 2) + ")"
}

// RelatorioOptico monta o relatório do canal pela tela.
func RelatorioOptico(ms []MedidaOptica, ds []DeteccaoTela, n int, duracao time.Duration) string {
	var b strings.Builder
	p := func(f string, a ...any) { fmt.Fprintf(&b, f, a...) }

	ordem := map[string][]string{}
	dados := map[string]map[string]map[string]*agregadoOptico{}
	for _, m := range ms {
		if dados[m.Exp] == nil {
			dados[m.Exp] = map[string]map[string]*agregadoOptico{}
		}
		if dados[m.Exp][m.Linha] == nil {
			dados[m.Exp][m.Linha] = map[string]*agregadoOptico{}
			ordem[m.Exp] = append(ordem[m.Exp], m.Linha)
		}
		a := dados[m.Exp][m.Linha][m.Modo.ID]
		if a == nil {
			a = &agregadoOptico{delta: m.Modo.Delta}
			dados[m.Exp][m.Linha][m.Modo.ID] = a
		}
		a.total++
		if m.Sucesso {
			a.ok++
		}
		a.erro += m.ErroByte
		a.good += m.Goodput
	}
	cel := func(exp, linha, modo string) *agregadoOptico { return dados[exp][linha][modo] }

	p("# Fresta: relatório da bancada óptica (tela e câmera)\n\n")
	p("Gerado em %s, %d repetições por condição, %d ensaios de canal e %d de detecção, em %s.\n\n",
		time.Now().Format("02/01/2006 15:04"), n, len(ms), len(ds), duracao.Round(time.Second))
	p("**Isto é simulação.** Os números dependem do modelo de tela e câmera abaixo e servem para comparar controles; ")
	p("os valores absolutos precisam ser confirmados com uma câmera real.\n\n")

	ref := optico.CenaPadrao()
	p("## Cenário de referência\n\n| Parâmetro | Valor |\n|---|---|\n")
	p("| Carga por ensaio | %d bytes aleatórios (tamanho de uma chave privada) |\n", CargaOptica)
	p("| Tela | %s x %s m (24 polegadas), %s cd/m² no branco, 60 Hz |\n", num(optico.LarguraTelaM, 2), num(optico.AlturaTelaM, 2), num(optico.BrancoCd, 0))
	for _, c := range []optico.Camera{optico.Celular, optico.Vigilancia} {
		p("| Câmera %s | foco %s px, %s quadros/s, exposição 1/%s s |\n", c.Nome, num(c.FocalPx, 0), num(c.FPS, 0), num(1/c.Exposicao, 0))
	}
	p("| Referência | celular de frente a %s m, %s lux, área de trabalho parada, vídeo sem perda |\n", num(ref.Distancia, 0), num(ref.Lux, 0))
	p("\nCada célula: **taxa de sucesso** (carga íntegra) · vazão média · fração de bytes errados antes da correção, ")
	p("entre os que a câmera viu. Os ensaios com e sem controle usam a mesma cena e o mesmo ruído (desenho pareado).\n\n")

	p("## Os três modos\n\n| Modo | Como transmite | Vazão bruta | Modulação | Para quem olha a tela |\n|---|---|---|---|---|\n")
	descr := map[string]string{
		"grade":  "quadros de 24 x 13 células com 4 níveis de cinza",
		"sutil":  "a mesma grade, contraste ±δ em pares complementares",
		"brilho": "a tela inteira ±δ, Manchester",
	}
	for _, id := range optico.OrdemModos {
		m := optico.Modos[id]
		f, ind := optico.Perceptibilidade(m)
		var bruta float64
		switch id {
		case "grade":
			bruta = optico.BytesPorQuadroGrade * f
		case "sutil":
			bruta = optico.BitsPorPeriodoSutil / 8 * f
		case "brilho":
			bruta = f / 8
		}
		mod := fmt.Sprintf("%s Hz", num(f, 0))
		if m.Delta > 0 {
			mod = fmt.Sprintf("δ = %s%%, %s Hz", num(100*m.Delta, 1), num(f, 0))
		}
		p("| %s | %s | %s B/s | %s | %s |\n", m.Nome, descr[id], num(bruta, 1), mod, indiceTexto(ind))
	}
	p("\nPerceptibilidade: amplitude da cintilação dividida pelo limiar do olho na mesma frequência ")
	p("(aproximação das curvas de de Lange e Kelly para tela clara). Acima de 1, quem olha a tela tende a notar.\n\n")

	for _, e := range ExperimentosOpticos {
		ls := ordem[e.ID]
		if len(ls) == 0 {
			continue
		}
		p("## %s\n\n*%s*\n\n", e.Titulo, e.Pergunta)
		modos := optico.OrdemModos
		if e.ID == "opt_contraste" {
			modos = []string{"sutil", "brilho"}
		}
		p("| Condição |")
		for _, id := range modos {
			p(" %s |", optico.Modos[id].Nome)
		}
		p("\n|---|")
		for range modos {
			p("---|")
		}
		p("\n")
		for _, l := range ls {
			p("| %s |", l)
			for _, id := range modos {
				a := cel(e.ID, l, id)
				s := a.celula()
				if e.ID == "opt_contraste" && a != nil {
					m := optico.Modos[id]
					m.Delta = a.delta
					_, ind := optico.Perceptibilidade(m)
					s += " · " + indiceTexto(ind)
				}
				p(" %s |", s)
			}
			p("\n")
		}
		if e.ID == "opt_linha_de_base" {
			p("| **alcance** |")
			for _, id := range modos {
				p(" %s |", alcanceOptico(dados, id))
			}
			p("\n")
		}
		p("\n")
	}

	// Detector.
	var tC, tP float64
	if len(ds) > 0 {
		var benC, benP []float64
		for _, d := range ds {
			if !d.Malicioso {
				benC = append(benC, d.Cintilacao)
				benP = append(benP, d.Padrao)
			}
		}
		tC, tP = limiar(benC), limiar(benP)
		p("## Detector na saída de vídeo\n\n")
		p("*Um agente no próprio computador, olhando o que vai para o monitor (sem câmera), acha a transmissão sem disparar com o uso normal?*\n\n")
		p("Duas pontuações em eventos por segundo (maior janela de 2 s), cada uma com limiar para no máximo 5%% de alarmes no uso legítimo: ")
		p("**cintilação** (mudanças pequenas e uniformes que se desfazem em seguida, limiar %s) e ", num(tC, 1))
		p("**padrão** (trocas grandes e isoladas da tela inteira, limiar %s). Alarme quando qualquer uma passa do limiar.\n\n", num(tP, 1))
		p("| Fonte | Tipo | Cintilação (média) | Padrão (média) | Alarmes |\n|---|---|---|---|---|\n")
		nomes := map[string]string{}
		for _, c := range optico.Conteudos {
			nomes[c.ID] = c.Nome
		}
		for _, id := range optico.OrdemModos {
			nomes[id] = "canal: " + optico.Modos[id].Nome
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
			var sc, sp float64
			var al, tot int
			mal := false
			for _, d := range ds {
				if d.Fonte != f {
					continue
				}
				mal = d.Malicioso
				sc += d.Cintilacao
				sp += d.Padrao
				tot++
				if d.Cintilacao > tC || d.Padrao > tP {
					al++
				}
			}
			tipo := "legítimo"
			if mal {
				tipo = "**canal**"
			}
			p("| %s | %s | %s | %s | %s |\n", nomes[f], tipo, num(sc/float64(tot), 1), num(sp/float64(tot), 1), pct(float64(al)/float64(tot)))
		}
		p("\n")
	}

	// Matriz.
	p("## Matriz canal × controle (tela)\n\n")
	p("Cada célula de controle mostra a taxa de sucesso sem → com o controle, na condição indicada.\n\n")
	p("| Canal | Alcance sem controle | Filtro de privacidade (celular a 45°, 2 m) | Câmera de segurança a 6 m com filtro | Vídeo na tela | Compressão média | Detector na saída de vídeo | Perceptível? |\n")
	p("|---|---|---|---|---|---|---|---|\n")
	par := func(exp, sem, com, modo string) string {
		a, b := cel(exp, sem, modo), cel(exp, com, modo)
		if a == nil || b == nil {
			return "n/d"
		}
		return pct(a.taxa()) + " → " + pct(b.taxa())
	}
	nomeConteudo := func(id string) string {
		for _, c := range optico.Conteudos {
			if c.ID == id {
				return c.Nome
			}
		}
		return id
	}
	for _, id := range optico.OrdemModos {
		p("| %s | %s |", optico.Modos[id].Nome, alcanceOptico(dados, id))
		p(" %s |", par("opt_angulo", "45°, sem filtro", "45°, filtro de privacidade", id))
		p(" %s |", par("opt_vigilancia", "6 m, sem filtro", "6 m, filtro de privacidade", id))
		p(" %s |", par("opt_conteudo", nomeConteudo("estatico"), nomeConteudo("video"), id))
		p(" %s |", par("opt_compressao", "sem perda", "média (2 níveis)", id))
		al, tot := 0, 0
		for _, d := range ds {
			if d.Fonte == id {
				tot++
				if d.Cintilacao > tC || d.Padrao > tP {
					al++
				}
			}
		}
		if tot > 0 {
			p(" %s |", pct(float64(al)/float64(tot)))
		} else {
			p(" n/d |")
		}
		_, ind := optico.Perceptibilidade(optico.Modos[id])
		p(" %s |\n", indiceTexto(ind))
	}
	p("\n")
	return b.String()
}

// alcanceOptico: maior distância da linha de base com sucesso >= LimiarAlcance.
func alcanceOptico(dados map[string]map[string]map[string]*agregadoOptico, modo string) string {
	melhor := 0.0
	maior := 0.0
	tem := false
	for _, d := range []float64{1, 2, 4, 8, 16, 32} {
		a := dados["opt_linha_de_base"][fmt.Sprintf("%s m", num(d, 0))][modo]
		if a == nil {
			continue
		}
		tem = true
		maior = d
		if a.taxa() >= LimiarAlcance {
			melhor = d
		}
	}
	switch {
	case !tem:
		return "n/d"
	case melhor == 0:
		return "< 1 m"
	case melhor == maior:
		return "≥ " + num(melhor, 0) + " m"
	}
	return num(melhor, 0) + " m"
}
