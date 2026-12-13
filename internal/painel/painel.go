// Package painel é a interface local de calibração: o computador transmite (som ou tela) e o
// celular, com uma página aberta pela rede local, grava sozinho e devolve a captura. Cada
// rodada é decodificada, comparada com a previsão da simulação e guardada.
package painel

import (
	"bufio"
	"crypto/rand"
	"crypto/tls"
	"embed"
	"encoding/binary"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"fresta/internal/acustico"
	"fresta/internal/calibracao"
	"fresta/internal/dsp"
	"fresta/internal/optico"
)

//go:embed web
var arquivosWeb embed.FS

// Registro de uma rodada concluída.
type Registro struct {
	ID        string               `json:"id"`
	Quando    time.Time            `json:"quando"`
	Canal     string               `json:"canal"`
	Modo      string               `json:"modo"`
	Semente   uint64               `json:"semente"`
	Condicao  Condicao             `json:"condicao"`
	Real      calibracao.Resultado `json:"real"`
	Previsto  Previsao             `json:"previsto"`
	Taxa      float64              `json:"taxa,omitempty"`      // som: amostras por segundo do celular
	Quadros   int                  `json:"quadros,omitempty"`   // tela: quadros recebidos
	Exposicao float64              `json:"exposicao,omitempty"` // tela: exposição usada no receptor
	Perdidos  int                  `json:"perdidos,omitempty"`  // tela: quadros que o computador não conseguiu desenhar a tempo
	Arquivo   string               `json:"arquivo,omitempty"`
}

// Rodada em andamento. Fases: aguardando (o celular ainda não começou), gravando, fim (o
// computador terminou de transmitir), processando, pronto, falhou.
type Rodada struct {
	Registro
	Fase    string  `json:"fase"`
	Duracao float64 `json:"duracao"`
	Falha   string  `json:"falha,omitempty"`
}

// Servidor do painel.
type Servidor struct {
	pasta   string
	Token   string
	mu      sync.Mutex
	rodada  *Rodada
	celular time.Time
	regs    []Registro
	proxima uint64
	prev    previsor

	// Enderecos que o celular pode abrir (preenchido por quem chama Servir).
	Enderecos []string
}

// Novo abre (ou cria) a pasta de dados e carrega as rodadas já feitas.
func Novo(pasta string) (*Servidor, error) {
	if err := os.MkdirAll(filepath.Join(pasta, "capturas"), 0o755); err != nil {
		return nil, err
	}
	s := &Servidor{pasta: pasta, Token: tokenSalvo(pasta), proxima: 1, prev: previsor{cache: map[string]*entradaPrevisao{}}}
	f, err := os.Open(filepath.Join(pasta, "ensaios.jsonl"))
	if err == nil {
		defer f.Close()
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			var r Registro
			if json.Unmarshal(sc.Bytes(), &r) == nil {
				s.regs = append(s.regs, r)
				s.proxima = max(s.proxima, r.Semente+1)
			}
		}
	}
	return s, nil
}

// tokenSalvo reaproveita o código da execução anterior, para o endereço do celular não mudar.
func tokenSalvo(pasta string) string {
	caminho := filepath.Join(pasta, "painel-codigo")
	if b, err := os.ReadFile(caminho); err == nil && len(strings.TrimSpace(string(b))) == 8 {
		return strings.TrimSpace(string(b))
	}
	t := tokenNovo()
	os.WriteFile(caminho, []byte(t), 0o600)
	return t
}

// tokenNovo: 8 letras fáceis de digitar no celular (sem 0/o, 1/l).
func tokenNovo() string {
	const letras = "abcdefghjkmnpqrstuvwxyz23456789"
	b := make([]byte, 8)
	rand.Read(b)
	for i := range b {
		b[i] = letras[int(b[i])%len(letras)]
	}
	return string(b)
}

// Servir escuta em 127.0.0.1:porta (HTTP, para o computador) e em todas as interfaces na
// porta+1 (HTTPS, para o celular). Bloqueia até um dos dois falhar.
func (s *Servidor) Servir(porta int, ips []string) error {
	cert, err := certificado(s.pasta, ips)
	if err != nil {
		return err
	}
	mux := s.rotas()
	erros := make(chan error, 2)
	go func() {
		srv := &http.Server{Addr: fmt.Sprintf("127.0.0.1:%d", porta), Handler: soLocal(mux), ReadHeaderTimeout: 10 * time.Second}
		erros <- srv.ListenAndServe()
	}()
	go func() {
		ln, err := net.Listen("tcp", fmt.Sprintf(":%d", porta+1))
		if err != nil {
			erros <- err
			return
		}
		srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second, TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}}}
		erros <- srv.ServeTLS(ln, "", "")
	}()
	return <-erros
}

// soLocal recusa Host diferente de 127.0.0.1 ou localhost (defesa contra DNS rebinding).
func soLocal(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.Host)
		if host != "127.0.0.1" && host != "localhost" {
			http.Error(w, "host recusado", http.StatusForbidden)
			return
		}
		h.ServeHTTP(w, r)
	})
}

const cookie = "fresta"

func (s *Servidor) autorizado(r *http.Request) bool {
	c, err := r.Cookie(cookie)
	return err == nil && c.Value == s.Token
}

func (s *Servidor) rotas() http.Handler {
	mux := http.NewServeMux()
	web, _ := fs.Sub(arquivosWeb, "web")
	estaticos := http.FileServerFS(web)

	// /p/<token> e /c/<token> gravam o cookie e servem a página do computador ou do celular.
	entrar := func(destino string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.PathValue("token") != s.Token {
				http.Error(w, "endereço inválido: confira o que o terminal mostrou", http.StatusForbidden)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: cookie, Value: s.Token, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: r.TLS != nil, MaxAge: 30 * 24 * 3600})
			// Serve a página direto, sem redirecionar: o Safari às vezes perde o cookie no redirecionamento.
			w.Header().Set("Cache-Control", "no-store")
			http.ServeFileFS(w, r, web, destino)
		}
	}
	mux.HandleFunc("GET /p/{token}", entrar("pc.html"))
	mux.HandleFunc("GET /c/{token}", entrar("celular.html"))

	protegido := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !s.autorizado(r) {
				http.Error(w, "abra o endereço com o código que o terminal mostrou", http.StatusUnauthorized)
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			h(w, r)
		}
	}
	mux.HandleFunc("GET /", protegido(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			r.URL.Path = "/pc.html"
		}
		estaticos.ServeHTTP(w, r)
	}))
	mux.HandleFunc("GET /api/estado", protegido(s.estado))
	mux.HandleFunc("GET /api/info", protegido(func(w http.ResponseWriter, r *http.Request) { responder(w, map[string]any{"celular": s.Enderecos}) }))
	mux.HandleFunc("POST /api/rodada", protegido(s.novaRodada))
	mux.HandleFunc("POST /api/rodada/gravando", protegido(s.fase("aguardando", "gravando")))
	mux.HandleFunc("POST /api/rodada/fim", protegido(s.fase("gravando", "fim")))
	mux.HandleFunc("POST /api/rodada/cancelar", protegido(s.cancelar))
	mux.HandleFunc("POST /api/rodada/captura", protegido(s.captura))
	mux.HandleFunc("GET /api/som.wav", protegido(s.som))
	mux.HandleFunc("GET /api/pagina", protegido(s.pagina))
	mux.HandleFunc("GET /api/ensaios", protegido(s.listar))
	mux.HandleFunc("DELETE /api/ensaios/{id}", protegido(s.apagar))
	mux.HandleFunc("GET /api/ensaios.csv", protegido(s.csv))
	return mux
}

func responder(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func (s *Servidor) estado(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.URL.Query().Get("quem") == "celular" {
		s.celular = time.Now()
	}
	var rd *Rodada
	if s.rodada != nil {
		c := *s.rodada
		rd = &c
	}
	responder(w, map[string]any{
		"rodada":  rd,
		"celular": time.Since(s.celular) < 3*time.Second,
		"proxima": s.proxima,
	})
}

func (s *Servidor) novaRodada(w http.ResponseWriter, r *http.Request) {
	var p struct {
		Canal    string   `json:"canal"`
		Modo     string   `json:"modo"`
		Condicao Condicao `json:"condicao"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&p); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	rd := &Rodada{Fase: "aguardando"}
	switch p.Canal {
	case "som":
		m, ok := acustico.Modos[p.Modo]
		if !ok {
			http.Error(w, "modo de som desconhecido", http.StatusBadRequest)
			return
		}
		rd.Duracao = m.Duracao(calibracao.TamanhoSom)
	case "tela":
		m, ok := optico.Modos[p.Modo]
		if !ok {
			http.Error(w, "modo de tela desconhecido", http.StatusBadRequest)
			return
		}
		tx, _ := optico.NovaTransmissao(m, calibracao.Carga(0, calibracao.TamanhoTela))
		rd.Duracao = tx.Duracao()
	default:
		http.Error(w, "canal deve ser som ou tela", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	rd.Registro = Registro{
		ID: fmt.Sprintf("%s-%d", time.Now().Format("20060102-150405"), s.proxima), Quando: time.Now(),
		Canal: p.Canal, Modo: p.Modo, Semente: s.proxima, Condicao: p.Condicao,
	}
	s.proxima++
	s.rodada = rd
	s.mu.Unlock()
	// A previsão começa já, para estar pronta quando a captura chegar.
	go s.prev.prever(p.Canal, p.Modo, p.Condicao)
	responder(w, rd)
}

// fase troca a fase da rodada atual se ela estiver na fase esperada.
func (s *Servidor) fase(de, para string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.rodada == nil || s.rodada.ID != r.URL.Query().Get("id") {
			http.Error(w, "rodada não é a atual", http.StatusConflict)
			return
		}
		if s.rodada.Fase == de {
			s.rodada.Fase = para
			if p, err := strconv.Atoi(r.URL.Query().Get("perdidos")); err == nil {
				s.rodada.Perdidos = p
			}
		}
		responder(w, s.rodada)
	}
}

func (s *Servidor) cancelar(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	if s.rodada != nil && s.rodada.Fase != "pronto" && s.rodada.Fase != "processando" {
		s.rodada = nil
	}
	s.mu.Unlock()
	responder(w, true)
}

// captura recebe o que o celular gravou: som em float32 little-endian (com ?taxa=), ou tela
// em blocos de [tempo float32][192 x 108 bytes de luma].
func (s *Servidor) captura(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	rd := s.rodada
	if rd == nil || rd.ID != r.URL.Query().Get("id") || (rd.Fase != "gravando" && rd.Fase != "fim") {
		s.mu.Unlock()
		http.Error(w, "nenhuma rodada esperando captura", http.StatusConflict)
		return
	}
	rd.Fase = "processando"
	reg := rd.Registro
	s.mu.Unlock()

	corpo, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 512<<20))
	if err != nil {
		s.falhar(reg.ID, "upload: "+err.Error())
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	q := r.URL.Query()
	go s.processar(reg, corpo, q)
	responder(w, true)
}

func (s *Servidor) falhar(id, msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rodada != nil && s.rodada.ID == id {
		s.rodada.Fase = "falhou"
		s.rodada.Falha = msg
	}
}

func (s *Servidor) processar(reg Registro, corpo []byte, q map[string][]string) {
	val := func(k string) float64 {
		if v, ok := q[k]; ok && len(v) > 0 {
			f, _ := strconv.ParseFloat(v[0], 64)
			return f
		}
		return 0
	}
	switch reg.Canal {
	case "som":
		taxa := val("taxa")
		if taxa < 8000 || len(corpo)%4 != 0 {
			s.falhar(reg.ID, "áudio inválido")
			return
		}
		x := make([]float32, len(corpo)/4)
		for i := range x {
			x[i] = math.Float32frombits(binary.LittleEndian.Uint32(corpo[4*i:]))
		}
		reg.Taxa = taxa
		reg.Arquivo = filepath.Join("capturas", reg.ID+".wav")
		dsp.EscreverWAV(filepath.Join(s.pasta, reg.Arquivo), x, int(math.Round(taxa)))
		reg.Real = calibracao.ReceberSom(x, taxa, reg.Modo, reg.Semente)
	case "tela":
		const bloco = 4 + optico.PixelsTela
		if len(corpo)%bloco != 0 || len(corpo) == 0 {
			s.falhar(reg.ID, "vídeo inválido")
			return
		}
		reg.Arquivo = filepath.Join("capturas", reg.ID+".quadros")
		os.WriteFile(filepath.Join(s.pasta, reg.Arquivo), corpo, 0o644)
		qs := LerQuadros(corpo)
		reg.Quadros = len(qs)
		tempoParado := len(qs) > 1 && qs[len(qs)-1].T <= qs[0].T
		if tempoParado {
			// Navegador sem relógio de quadro: supõe 30 quadros por segundo.
			for j := range qs {
				qs[j].T = float64(j) / 30
			}
		}
		reg.Exposicao = val("exposicao")
		if reg.Exposicao < 1e-5 || reg.Exposicao > 0.1 {
			reg.Exposicao = calibracao.ExposicaoSuposta
		}
		fps := 0.0
		if n := len(qs); n > 1 && qs[n-1].T > qs[0].T {
			fps = float64(n-1) / (qs[n-1].T - qs[0].T)
		}
		det := fmt.Sprintf("%d quadros a %.1f quadros/s, exposição %.1f ms", len(qs), fps, 1000*reg.Exposicao)
		if tempoParado {
			det += "; o celular não mandou o tempo dos quadros (suposto 30 por segundo)"
		}
		if sm := int(val("semMarcador")); sm > 0 {
			det += fmt.Sprintf("; %d quadros sem os marcadores confirmados (celular mexeu ou perdeu a tela)", sm)
		}
		if reg.Perdidos > 0 {
			det += fmt.Sprintf("; ATENÇÃO: o computador perdeu %d quadros da transmissão", reg.Perdidos)
		}
		reg.Real = calibracao.CompararTela(optico.Modos[reg.Modo], qs, reg.Exposicao, reg.Semente, det)
	}
	reg.Previsto = s.prev.prever(reg.Canal, reg.Modo, reg.Condicao)
	if err := s.guardar(reg); err != nil {
		s.falhar(reg.ID, "gravar resultado: "+err.Error())
		return
	}
	s.mu.Lock()
	if s.rodada != nil && s.rodada.ID == reg.ID {
		s.rodada.Registro = reg
		s.rodada.Fase = "pronto"
	}
	s.mu.Unlock()
}

// LerQuadros decodifica a captura de tela enviada pelo celular.
func LerQuadros(corpo []byte) []optico.QuadroCamera {
	const bloco = 4 + optico.PixelsTela
	qs := make([]optico.QuadroCamera, 0, len(corpo)/bloco)
	for o := 0; o+bloco <= len(corpo); o += bloco {
		t := math.Float32frombits(binary.LittleEndian.Uint32(corpo[o:]))
		pix := make([]float32, optico.PixelsTela)
		for i, b := range corpo[o+4 : o+bloco] {
			pix[i] = float32(b)
		}
		qs = append(qs, optico.QuadroCamera{Pix: pix, L: optico.LarguraTela, A: optico.AlturaTela, T: float64(t)})
	}
	return qs
}

func (s *Servidor) guardar(reg Registro) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.regs = append(s.regs, reg)
	return s.reescrever()
}

// reescrever grava todos os registros (chamar com o mutex).
func (s *Servidor) reescrever() error {
	tmp := filepath.Join(s.pasta, "ensaios.jsonl.tmp")
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(f)
	for _, r := range s.regs {
		enc.Encode(r)
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(s.pasta, "ensaios.jsonl"))
}

func sementeDaURL(r *http.Request) (uint64, error) {
	v, err := strconv.ParseUint(r.URL.Query().Get("semente"), 10, 64)
	if err != nil {
		return 0, errors.New("semente inválida")
	}
	return v, nil
}

func (s *Servidor) som(w http.ResponseWriter, r *http.Request) {
	sem, err := sementeDaURL(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	modo := r.URL.Query().Get("modo")
	onda, err := acustico.GerarOnda(modo, calibracao.Carga(sem, calibracao.TamanhoSom), 48000)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	// Meio segundo de silêncio antes e depois, para a placa de som acordar.
	pad := make([]float32, 24000)
	onda = append(append(pad, onda...), pad...)
	tmp, err := os.CreateTemp("", "fresta-*.wav")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	tmp.Close()
	defer os.Remove(tmp.Name())
	if err := dsp.EscreverWAV(tmp.Name(), onda, 48000); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	http.ServeFile(w, r, tmp.Name())
}

func (s *Servidor) pagina(w http.ResponseWriter, r *http.Request) {
	sem, err := sementeDaURL(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	m, ok := optico.Modos[r.URL.Query().Get("modo")]
	if !ok {
		http.Error(w, "modo desconhecido", http.StatusBadRequest)
		return
	}
	d, err := optico.Pagina(m, calibracao.Carga(sem, calibracao.TamanhoTela), 5)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	responder(w, d)
}

func (s *Servidor) listar(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	regs := s.regs
	if regs == nil {
		regs = []Registro{}
	}
	responder(w, regs)
}

func (s *Servidor) apagar(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, reg := range s.regs {
		if reg.ID == id {
			s.regs = append(s.regs[:i], s.regs[i+1:]...)
			if reg.Arquivo != "" && !strings.Contains(reg.Arquivo, "..") {
				os.Remove(filepath.Join(s.pasta, reg.Arquivo))
			}
			if err := s.reescrever(); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			responder(w, true)
			return
		}
	}
	http.Error(w, "não encontrado", http.StatusNotFound)
}

func (s *Servidor) csv(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	regs := append([]Registro(nil), s.regs...)
	s.mu.Unlock()
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="calibracao.csv"`)
	cw := csv.NewWriter(w)
	cw.Write([]string{"id", "quando", "canal", "modo", "semente", "distancia_m", "distancia_equivalente_m", "angulo_graus", "lux", "filtro_privacidade",
		"compressao_niveis", "ambiente", "nivel_db_1m", "alto_falante", "real_sucesso", "real_etapa", "real_erro",
		"previsto_taxa_sucesso", "previsto_erro_medio", "previsto_n", "taxa_audio_hz", "quadros", "exposicao_s", "detalhe", "nota"})
	f := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	for _, g := range regs {
		c := g.Condicao
		deq := c.Distancia
		if g.Canal == "tela" {
			deq = DistanciaEquivalente(c)
		}
		cw.Write([]string{g.ID, g.Quando.Format(time.RFC3339), g.Canal, g.Modo, strconv.FormatUint(g.Semente, 10), f(c.Distancia), f(deq), f(c.Angulo), f(c.Lux),
			strconv.FormatBool(c.Filtro), f(c.Compressao), c.Ambiente, f(c.NivelDB), c.Alto, strconv.FormatBool(g.Real.Sucesso), g.Real.Etapa, f(g.Real.Erro),
			f(g.Previsto.TaxaSucesso), f(g.Previsto.Erro), strconv.Itoa(g.Previsto.N), f(g.Taxa), strconv.Itoa(g.Quadros), f(g.Exposicao), g.Real.Detalhe, c.Nota})
	}
	cw.Flush()
}
