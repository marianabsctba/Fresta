// Fresta: bancada de pesquisa sobre exfiltração por canais físicos em redes isoladas,
// com foco em medir o que as defesas conseguem fazer.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"fresta/internal/acustico"
	"fresta/internal/bancada"
	"fresta/internal/defesa"
	"fresta/internal/dsp"
	"fresta/internal/painel"
	"fresta/internal/sala"
)

const ajuda = `Panthera Fresta: bancada de canais físicos de exfiltração, do ponto de vista da defesa.

Uso:
  fresta bancada  [-n 10] [-canal acustico|optico|todos] [-saida resultados] [-so experimentos] [-sem-detector]
  fresta gerar    -modo rapido|robusto|ultrassom (-texto "..." | -entrada arquivo) -saida sinal.wav [-taxa 48000]
  fresta receber  -entrada gravacao.wav [-saida carga.bin]
  fresta detectar -entrada gravacao.wav
  fresta simular  -entrada sinal.wav -saida gravacao.wav [-distancia 1] [-ambiente escritorio] [controles]
  fresta painel   [-porta 8746] [-dados calibracao]

painel abre a calibração com aparelhos reais: o computador transmite e o celular, pela rede
local, grava sozinho cada rodada; o painel compara o resultado com a simulação.

gerar e receber servem para validar a simulação com aparelhos reais: toque o WAV gerado num
computador e grave com outro aparelho. A carga é transmitida às claras, sem disfarce.
`

func main() {
	if len(os.Args) < 2 {
		fmt.Print(ajuda)
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "bancada":
		err = cmdBancada(os.Args[2:])
	case "gerar":
		err = cmdGerar(os.Args[2:])
	case "receber":
		err = cmdReceber(os.Args[2:])
	case "detectar":
		err = cmdDetectar(os.Args[2:])
	case "simular":
		err = cmdSimular(os.Args[2:])
	case "painel":
		err = cmdPainel(os.Args[2:])
	default:
		fmt.Print(ajuda)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "erro:", err)
		os.Exit(1)
	}
}

func progresso(rotulo string) func(int, int) {
	ultimo := time.Now()
	var mu sync.Mutex
	return func(f, t int) {
		mu.Lock()
		defer mu.Unlock()
		if f == t || time.Since(ultimo) > 2*time.Second {
			ultimo = time.Now()
			fmt.Fprintf(os.Stderr, "\r%s: %d de %d", rotulo, f, t)
			if f == t {
				fmt.Fprintln(os.Stderr)
			}
		}
	}
}

func cmdBancada(args []string) error {
	fs := flag.NewFlagSet("bancada", flag.ExitOnError)
	n := fs.Int("n", 10, "repetições por condição")
	saida := fs.String("saida", "resultados", "pasta dos resultados")
	canal := fs.String("canal", "todos", "acustico, optico ou todos")
	so := fs.String("so", "", "só estes experimentos, separados por vírgula (detector e opt_detector incluem os detectores)")
	semDet := fs.Bool("sem-detector", false, "pula a avaliação dos detectores")
	fs.Parse(args)

	pedidos := map[string]bool{}
	for _, s := range strings.Split(*so, ",") {
		if s = strings.TrimSpace(s); s != "" {
			pedidos[s] = true
		}
	}
	if err := os.MkdirAll(*saida, 0o755); err != nil {
		return err
	}
	if *canal == "acustico" || *canal == "todos" {
		if err := bancadaAcustica(*n, *saida, pedidos, *semDet); err != nil {
			return err
		}
	}
	if *canal == "optico" || *canal == "todos" {
		if err := bancadaOptica(*n, *saida, pedidos, *semDet); err != nil {
			return err
		}
	}
	return nil
}

func bancadaAcustica(n int, saida string, pedidos map[string]bool, semDet bool) error {
	inicio := time.Now()
	ms := bancada.Rodar(bancada.Montar(n, pedidos), progresso("som: ensaios do canal"))
	var ds []bancada.Deteccao
	if !semDet && (len(pedidos) == 0 || pedidos["detector"]) {
		ds = bancada.RodarDeteccao(n, progresso("som: ensaios do detector"))
	}
	if len(ms) == 0 && len(ds) == 0 {
		return nil
	}
	if err := bancada.EscreverCSV(filepath.Join(saida, "ensaios-acustico.csv"), ms); err != nil {
		return err
	}
	if len(ds) > 0 {
		if err := bancada.EscreverCSVDeteccao(filepath.Join(saida, "deteccao-acustico.csv"), ds); err != nil {
			return err
		}
	}
	caminho := filepath.Join(saida, "relatorio-acustico.md")
	if err := os.WriteFile(caminho, []byte(bancada.Relatorio(ms, ds, n, time.Since(inicio))), 0o644); err != nil {
		return err
	}
	fmt.Println("relatório em", caminho)
	return nil
}

func bancadaOptica(n int, saida string, pedidos map[string]bool, semDet bool) error {
	inicio := time.Now()
	ms := bancada.RodarOptico(bancada.MontarOptico(n, pedidos), progresso("tela: ensaios do canal"))
	var ds []bancada.DeteccaoTela
	if !semDet && (len(pedidos) == 0 || pedidos["opt_detector"]) {
		ds = bancada.RodarDeteccaoTela(n, progresso("tela: ensaios do detector"))
	}
	if len(ms) == 0 && len(ds) == 0 {
		return nil
	}
	if err := bancada.EscreverCSVOptico(filepath.Join(saida, "ensaios-optico.csv"), ms); err != nil {
		return err
	}
	if len(ds) > 0 {
		if err := bancada.EscreverCSVDeteccaoTela(filepath.Join(saida, "deteccao-optico.csv"), ds); err != nil {
			return err
		}
	}
	caminho := filepath.Join(saida, "relatorio-optico.md")
	if err := os.WriteFile(caminho, []byte(bancada.RelatorioOptico(ms, ds, n, time.Since(inicio))), 0o644); err != nil {
		return err
	}
	fmt.Println("relatório em", caminho)
	return nil
}

func cmdGerar(args []string) error {
	fs := flag.NewFlagSet("gerar", flag.ExitOnError)
	modo := fs.String("modo", "robusto", "rapido, robusto ou ultrassom")
	texto := fs.String("texto", "", "texto a transmitir")
	entrada := fs.String("entrada", "", "arquivo a transmitir")
	saida := fs.String("saida", "sinal.wav", "WAV de saída")
	taxa := fs.Int("taxa", 48000, "taxa de amostragem")
	fs.Parse(args)
	carga := []byte(*texto)
	if *entrada != "" {
		var err error
		if carga, err = os.ReadFile(*entrada); err != nil {
			return err
		}
	}
	onda, err := acustico.GerarOnda(*modo, carga, float64(*taxa))
	if err != nil {
		return err
	}
	if err := dsp.EscreverWAV(*saida, onda, *taxa); err != nil {
		return err
	}
	fmt.Printf("%s: %d bytes no modo %s, %.1f s\n", *saida, len(carga), *modo, float64(len(onda))/float64(*taxa))
	return nil
}

func cmdReceber(args []string) error {
	fs := flag.NewFlagSet("receber", flag.ExitOnError)
	entrada := fs.String("entrada", "", "gravação WAV")
	saida := fs.String("saida", "", "onde gravar a carga recebida")
	fs.Parse(args)
	x, taxa, err := dsp.LerWAV(*entrada)
	if err != nil {
		return err
	}
	r := acustico.Receber(x, float64(taxa), nil)
	fmt.Printf("etapa: %s\nmodo: %s\ncorrelação da varredura: %.2f\n", r.Etapa, r.Modo, r.Correlacao)
	if r.Etapa != "ok" {
		return nil
	}
	fmt.Printf("bytes: %d, corrigidos pelo Reed-Solomon: %d, duração: %.1f s\n", len(r.Carga), r.Corrigidos, r.Segundos)
	if *saida != "" {
		return os.WriteFile(*saida, r.Carga, 0o644)
	}
	fmt.Printf("carga: %q\n", r.Carga)
	return nil
}

func cmdDetectar(args []string) error {
	fs := flag.NewFlagSet("detectar", flag.ExitOnError)
	entrada := fs.String("entrada", "", "gravação WAV")
	fs.Parse(args)
	x, taxa, err := dsp.LerWAV(*entrada)
	if err != nil {
		return err
	}
	p := defesa.Analisar(x, float64(taxa))
	fmt.Printf("pontuação ultrassom: %.2f\npontuação tonal: %.1f trilhas curtas por segundo\n", p.Ultrassom, p.Tonal)
	fmt.Println("compare com os limiares do relatório da bancada (seção Detector acústico)")
	return nil
}

func cmdSimular(args []string) error {
	fs := flag.NewFlagSet("simular", flag.ExitOnError)
	entrada := fs.String("entrada", "", "WAV do transmissor")
	saida := fs.String("saida", "gravacao.wav", "WAV como o receptor ouviria")
	dist := fs.Float64("distancia", 1, "metros")
	amb := fs.String("ambiente", "escritorio", "silencioso, escritorio ou datacenter")
	nivel := fs.Float64("nivel", 65, "dB SPL a 1 m")
	filtro := fs.Float64("filtro", 0, "passa-baixa na saída, Hz (0 desliga)")
	jam := fs.Float64("jamming", 0, "interferência ultrassônica no receptor, dB SPL (0 desliga)")
	masc := fs.Float64("mascaramento", 0, "ruído de mascaramento, dB SPL (0 desliga)")
	aten := fs.Float64("atenuacao", 0, "limite de volume, dB")
	fs.Parse(args)
	x, taxa, err := dsp.LerWAV(*entrada)
	if err != nil {
		return err
	}
	c := sala.Padrao()
	c.TaxaTx, c.TaxaRx = float64(taxa), float64(taxa)
	c.Distancia, c.NivelDB = *dist, *nivel
	c.FiltroTxHz, c.JammingDB, c.MascaramentoDB, c.AtenuacaoTxDB = *filtro, *jam, *masc, *aten
	achou := false
	for _, a := range sala.Ambientes {
		if strings.EqualFold(strings.ReplaceAll(a.Nome, "ó", "o"), *amb) {
			c.Ambiente, achou = a, true
		}
	}
	if !achou {
		return fmt.Errorf("ambiente desconhecido: %s", *amb)
	}
	y := sala.Propagar(x, c)
	// Normaliza para o WAV não saturar; a relação sinal/ruído é preservada.
	pico := 0.0
	for _, v := range y {
		if a := float64(v); a > pico {
			pico = a
		} else if -a > pico {
			pico = -a
		}
	}
	if pico > 0 {
		for i := range y {
			y[i] = float32(0.9 * float64(y[i]) / pico)
		}
	}
	return dsp.EscreverWAV(*saida, y, taxa)
}

func cmdPainel(args []string) error {
	fs := flag.NewFlagSet("painel", flag.ExitOnError)
	porta := fs.Int("porta", 8746, "porta do painel no computador (o celular usa a seguinte)")
	dados := fs.String("dados", "calibracao", "pasta das rodadas e capturas")
	fs.Parse(args)
	s, err := painel.Novo(*dados)
	if err != nil {
		return err
	}
	ips := painel.IPsLocais()
	for _, ip := range ips {
		s.Enderecos = append(s.Enderecos, fmt.Sprintf("https://%s:%d/c/%s", ip, *porta+1, s.Token))
	}
	fmt.Printf("Painel no computador: http://127.0.0.1:%d/p/%s\n", *porta, s.Token)
	for _, u := range s.Enderecos {
		fmt.Printf("No celular (mesma rede): %s\n", u)
	}
	fmt.Println("Ctrl+C encerra.")
	return s.Servir(*porta, ips)
}
