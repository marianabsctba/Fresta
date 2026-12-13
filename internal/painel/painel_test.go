package painel

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"fresta/internal/calibracao"
	"fresta/internal/dsp"
	"fresta/internal/optico"
	"fresta/internal/sala"
)

type cliente struct {
	t   *testing.T
	srv *httptest.Server
	tok string
}

func (c cliente) fazer(metodo, caminho string, corpo []byte, saida any) int {
	req, _ := http.NewRequest(metodo, c.srv.URL+caminho, bytes.NewReader(corpo))
	req.AddCookie(&http.Cookie{Name: cookie, Value: c.tok})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	if saida != nil {
		json.NewDecoder(resp.Body).Decode(saida)
	}
	return resp.StatusCode
}

func (c cliente) esperar(id, fase string) Rodada {
	for i := 0; i < 600; i++ {
		var e struct{ Rodada *Rodada }
		c.fazer("GET", "/api/estado", nil, &e)
		if e.Rodada != nil && e.Rodada.ID == id && (e.Rodada.Fase == fase || e.Rodada.Fase == "falhou") {
			return *e.Rodada
		}
		time.Sleep(100 * time.Millisecond)
	}
	c.t.Fatalf("rodada %s não chegou a %s", id, fase)
	return Rodada{}
}

func novo(t *testing.T) cliente {
	s, err := Novo(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(s.rotas())
	t.Cleanup(srv.Close)
	return cliente{t, srv, s.Token}
}

func TestSemCookieRecusa(t *testing.T) {
	c := novo(t)
	c.tok = "errado"
	if st := c.fazer("GET", "/api/estado", nil, nil); st != http.StatusUnauthorized {
		t.Fatalf("status %d", st)
	}
}

// Rodada de som de ponta a ponta: o "celular" grava o WAV servido, passado pela sala simulada.
func TestRodadaSom(t *testing.T) {
	c := novo(t)
	var rd Rodada
	corpo, _ := json.Marshal(map[string]any{"canal": "som", "modo": "robusto", "condicao": Condicao{Distancia: 0.5, Ambiente: "escritório", NivelDB: 65, Alto: "notebook"}})
	c.fazer("POST", "/api/rodada", corpo, &rd)
	c.fazer("POST", "/api/rodada/gravando?id="+rd.ID, nil, nil)

	req, _ := http.NewRequest("GET", fmt.Sprintf("%s/api/som.wav?modo=robusto&semente=%d", c.srv.URL, rd.Semente), nil)
	req.AddCookie(&http.Cookie{Name: cookie, Value: c.tok})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	wav := new(bytes.Buffer)
	wav.ReadFrom(resp.Body)
	resp.Body.Close()
	caminho := t.TempDir() + "/s.wav"
	if err := writeFile(caminho, wav.Bytes()); err != nil {
		t.Fatal(err)
	}
	x, taxa, err := dsp.LerWAV(caminho)
	if err != nil {
		t.Fatal(err)
	}
	cen := sala.Padrao()
	cen.Distancia = 0.5
	gravado := sala.Propagar(x, cen)
	_ = taxa

	c.fazer("POST", "/api/rodada/fim?id="+rd.ID, nil, nil)
	buf := new(bytes.Buffer)
	binary.Write(buf, binary.LittleEndian, gravado)
	if st := c.fazer("POST", "/api/rodada/captura?taxa=48000&id="+rd.ID, buf.Bytes(), nil); st != 200 {
		t.Fatalf("captura: %d", st)
	}
	fim := c.esperar(rd.ID, "pronto")
	if fim.Fase != "pronto" || !fim.Real.Sucesso {
		t.Fatalf("fase %s, real %+v", fim.Fase, fim.Real)
	}
	if fim.Previsto.N != RepeticoesPrevisao {
		t.Fatalf("previsão %+v", fim.Previsto)
	}
	var regs []Registro
	c.fazer("GET", "/api/ensaios", nil, &regs)
	if len(regs) != 1 {
		t.Fatalf("%d registros", len(regs))
	}
}

// Rodada de tela: o "celular" manda quadros já endireitados no formato da página.
func TestRodadaTela(t *testing.T) {
	c := novo(t)
	var rd Rodada
	corpo, _ := json.Marshal(map[string]any{"canal": "tela", "modo": "grade", "condicao": Condicao{Distancia: 1, Lux: 300, Compressao: 1, Polegadas: 24, FracaoTela: 0.8}})
	c.fazer("POST", "/api/rodada", corpo, &rd)
	c.fazer("POST", "/api/rodada/gravando?id="+rd.ID, nil, nil)

	tx, _ := optico.NovaTransmissao(optico.Modos["grade"], calibracao.Carga(rd.Semente, calibracao.TamanhoTela))
	ren := optico.NovoRenderizador(tx, "estatico", 5, 1)
	buf := new(bytes.Buffer)
	for j := 0; float64(j)/30 < 1+tx.Duracao()+0.5; j++ {
		binary.Write(buf, binary.LittleEndian, float32(float64(j)/30))
		q := ren.Quadro(int(float64(j) / 30 * optico.Atualizacao))
		for _, v := range q {
			buf.WriteByte(byte(math.Round(255 * math.Pow(float64(v), 1/2.2))))
		}
	}
	c.fazer("POST", "/api/rodada/fim?id="+rd.ID, nil, nil)
	if st := c.fazer("POST", "/api/rodada/captura?id="+rd.ID, buf.Bytes(), nil); st != 200 {
		t.Fatalf("captura: %d", st)
	}
	fim := c.esperar(rd.ID, "pronto")
	if fim.Fase != "pronto" || !fim.Real.Sucesso {
		t.Fatalf("fase %s %s, real %+v", fim.Fase, fim.Falha, fim.Real)
	}
}

func TestDistanciaEquivalente(t *testing.T) {
	// 24 polegadas, área inteira: a mesma distância.
	if d := DistanciaEquivalente(Condicao{Distancia: 2, Polegadas: 24, FracaoTela: 1}); math.Abs(d-2) > 0.05 {
		t.Fatalf("%.3f", d)
	}
}

func writeFile(caminho string, b []byte) error { return os.WriteFile(caminho, b, 0o644) }
