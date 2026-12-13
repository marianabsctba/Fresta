"use strict";

// Painel do computador: monta a rodada, transmite (som ou tela) quando o celular avisa que
// está gravando, e mostra o resultado real ao lado da previsão.

const MODOS = {
  som: [["rapido", "rápido (1,5 a 7,9 kHz)"], ["robusto", "robusto"], ["ultrassom", "ultrassom (18 a 19,6 kHz)"]],
  tela: [["grade", "grade visível"], ["sutil", "grade sutil (2%)"], ["brilho", "brilho da tela (lento)"]],
};

const $ = (s) => document.querySelector(s);
const dormir = (ms) => new Promise((r) => setTimeout(r, ms));
let canal = "som";
let parar = false;
let rodando = false;
let estado = { rodada: null, celular: false };

async function api(caminho, opcoes) {
  const r = await fetch(caminho, opcoes);
  if (!r.ok) throw new Error((await r.text()) || r.statusText);
  const tipo = r.headers.get("Content-Type") || "";
  return tipo.includes("json") ? r.json() : r;
}

function postar(caminho, corpo) {
  return api(caminho, { method: "POST", headers: { "Content-Type": "application/json" }, body: corpo ? JSON.stringify(corpo) : "" });
}

// ----- formulário -----

function escolherCanal(c) {
  canal = c;
  for (const b of document.querySelectorAll("#canais button")) b.classList.toggle("ativo", b.dataset.canal === c);
  for (const el of document.querySelectorAll("[data-so]")) el.hidden = el.dataset.so !== c;
  $("#modo").innerHTML = MODOS[c].map(([v, n]) => `<option value="${v}">${n}</option>`).join("");
}

document.querySelectorAll("#canais button").forEach((b) => b.addEventListener("click", () => !rodando && escolherCanal(b.dataset.canal)));
escolherCanal("som");

function numero(id) {
  return parseFloat($(id).value.replace(",", ".")) || 0;
}

function lerCondicao() {
  const c = { distancia: numero("#distancia"), nota: $("#nota").value.trim() };
  if (canal === "som") {
    c.ambiente = $("#ambiente").value;
    c.nivelDB = numero("#nivel");
    c.alto = $("#alto").value;
  } else {
    c.angulo = numero("#angulo");
    c.lux = numero("#lux");
    c.filtro = $("#filtro").checked;
    c.compressao = numero("#compressao");
    c.polegadas = numero("#polegadas");
    const dpr = window.devicePixelRatio || 1;
    const g = geometria(screen.width * dpr, screen.height * dpr);
    c.fracaoTela = (192 * g.s) / (screen.width * dpr);
  }
  return c;
}

// ----- estado do servidor -----

async function atualizarEstado() {
  try {
    estado = await api("/api/estado");
  } catch (e) {
    estado = { rodada: null, celular: false };
  }
  const chip = $("#chip-celular");
  chip.classList.toggle("ok", estado.celular);
  chip.textContent = estado.celular ? "celular conectado" : "celular desconectado";
}
setInterval(atualizarEstado, 400);

async function esperarFase(id, fases, limite, aoEsperar) {
  const fim = Date.now() + limite;
  while (Date.now() < fim) {
    if (parar) throw new Error("cancelado");
    await atualizarEstado();
    const r = estado.rodada;
    if (!r || r.id !== id) throw new Error("a rodada foi cancelada");
    if (fases.includes(r.fase)) return r;
    if (aoEsperar) aoEsperar(r);
    await dormir(250);
  }
  throw new Error("tempo esgotado");
}

function status(texto, detalhe) {
  $("#status").innerHTML = texto + (detalhe ? `<small>${detalhe}</small>` : "");
}

// ----- som -----

let audio = null;

async function tocar(rd) {
  const r = await api(`/api/som.wav?modo=${rd.modo}&semente=${rd.semente}`);
  const buf = await audio.decodeAudioData(await r.arrayBuffer());
  await esperarFase(rd.id, ["gravando"], 60000, () => status("Esperando o celular começar a gravar…", "Deixe a página do celular aberta, com a tela ligada."));
  await dormir(300);
  status(`Tocando ${rd.modo}…`, `${buf.duration.toFixed(1)} s`);
  await new Promise((fim) => {
    const fonte = audio.createBufferSource();
    fonte.buffer = buf;
    fonte.connect(audio.destination);
    fonte.onended = fim;
    fonte.start();
    const vigia = setInterval(() => {
      if (parar) {
        fonte.stop();
        clearInterval(vigia);
      }
    }, 100);
    fonte.addEventListener("ended", () => clearInterval(vigia));
  });
}

// ----- tela -----

// Geometria do palco: área virtual de 192 x 108 com margem para os marcadores (-12 a 204,
// -12 a 120), escala inteira em pixels do aparelho para cada pixel simulado ficar igual.
const MARCADORES = [[-7, -7], [199, -7], [-7, 115], [199, 115]];
const LADO_MARCADOR = 10;

function geometria(W, H) {
  const s = Math.max(1, Math.floor(Math.min(W / 218, H / 134)));
  return { s, ox: Math.round((W - 192 * s) / 2), oy: Math.round((H - 108 * s) / 2) };
}

const GAMA = new Float32Array(65536);
for (let i = 0; i < GAMA.length; i++) GAMA[i] = 255 * Math.pow(i / 65535, 1 / 2.2);

// quantizar reproduz optico.QuantizarMonitor (contas em float32, como no Go).
const f32 = Math.fround;
function quantizar(l, limiar) {
  const v = GAMA[Math.floor(f32(f32(l * 65535) + 0.5))];
  return Math.min(255, Math.floor(f32(v + f32((limiar + 0.5) / 64))));
}

const palco = {
  el: $("#palco"),
  canvas: $("#palco canvas"),
  dados: null,
  t0: null,
  n: null,
  fim: null,
  abrir() {
    this.el.style.display = "block";
    if (this.el.requestFullscreen) this.el.requestFullscreen().catch(() => {});
    this.off = document.createElement("canvas");
    this.off.width = 192;
    this.off.height = 108;
    this.octx = this.off.getContext("2d");
    this.img = this.octx.createImageData(192, 108);
    this.lin = new Float32Array(192 * 108);
    this.aberto = true;
    requestAnimationFrame((t) => this.quadro(t));
  },
  fechar() {
    this.aberto = false;
    this.el.style.display = "none";
    if (document.fullscreenElement) document.exitFullscreen().catch(() => {});
  },
  preparar(d) {
    this.dados = d;
    this.t0 = null;
    this.n = null;
    this.total = Math.round(d.duracao * 60);
  },
  transmitir() {
    // Um segundo de conteúdo parado antes do sinal, como na simulação.
    this.t0 = performance.now() + 1000;
    this.perdidos = 0;
    return new Promise((r) => (this.fim = r));
  },
  quadro(agora) {
    if (!this.aberto) return;
    requestAnimationFrame((t) => this.quadro(t));
    const c = this.canvas;
    const dpr = window.devicePixelRatio || 1;
    const W = Math.round(c.clientWidth * dpr), H = Math.round(c.clientHeight * dpr);
    if (c.width !== W || c.height !== H) {
      c.width = W;
      c.height = H;
      this.n = null;
    }
    if (!this.dados) return;
    const n = this.t0 === null ? -1 : Math.floor(((agora - this.t0) * 60) / 1000);
    if (this.t0 !== null && n > this.total + 30 && this.fim) {
      const f = this.fim;
      this.fim = null;
      f();
    }
    const nn = Math.max(-1, n);
    if (nn === this.n) return;
    // Quadro de atualização pulado no meio do sinal: o navegador não desenhou a tempo.
    if (this.n !== null && nn >= 0 && this.n < this.total) this.perdidos += Math.max(0, Math.min(nn, this.total) - this.n - 1);
    this.n = nn;
    this.desenhar(nn, W, H);
  },
  desenhar(n, W, H) {
    const d = this.dados;
    const lin = this.lin;
    for (let i = 0; i < lin.length; i++) lin[i] = d.base[i];
    if (n >= 0) aplicar(d, n, lin);
    const px = this.img.data;
    for (let y = 0; y < 108; y++) {
      const b = (y % 8) * 8;
      for (let x = 0; x < 192; x++) {
        const i = y * 192 + x;
        const l = Math.min(1, Math.max(0, lin[i]));
        const q = quantizar(l, d.bayer[b + (x % 8)]);
        px[4 * i] = px[4 * i + 1] = px[4 * i + 2] = q;
        px[4 * i + 3] = 255;
      }
    }
    this.octx.putImageData(this.img, 0, 0);
    const ctx = this.canvas.getContext("2d");
    const g = geometria(W, H);
    ctx.fillStyle = "#000";
    ctx.fillRect(0, 0, W, H);
    ctx.fillStyle = "#ff00ff";
    for (const [mx, my] of MARCADORES) {
      ctx.fillRect(g.ox + (mx - LADO_MARCADOR / 2) * g.s, g.oy + (my - LADO_MARCADOR / 2) * g.s, LADO_MARCADOR * g.s, LADO_MARCADOR * g.s);
    }
    ctx.imageSmoothingEnabled = false;
    ctx.drawImage(this.off, g.ox, g.oy, 192 * g.s, 108 * g.s);
  },
};

// aplicar reproduz optico.(grade|sutil|brilho).Aplicar no quadro de atualização n.
function aplicar(d, n, lin) {
  const C = d.colunas, L = d.linhas, cel = d.celula, topo = d.topo;
  const pintar = (c, r, f) => {
    for (let y = topo + r * cel; y < topo + (r + 1) * cel; y++) {
      for (let x = c * cel; x < (c + 1) * cel; x++) lin[y * 192 + x] = f(lin[y * 192 + x]);
    }
  };
  const meia = n % d.periodo >= d.periodo / 2 ? -1 : 1;
  if (d.modo === "grade") {
    const f = Math.floor(n / d.periodo);
    if (f >= d.quadros.length * d.voltas) return;
    const s = d.quadros[f % d.quadros.length];
    for (let r = 0; r < L; r++) for (let c = 0; c < C; c++) {
      const v = f32(d.niveis[s[r * C + c]]);
      pintar(c, r, () => v);
    }
  } else if (d.modo === "sutil") {
    const porPeriodo = (L - 1) * C;
    const p = Math.floor(n / d.periodo);
    if (p >= d.bits.length / porPeriodo) return;
    for (let r = 0; r < L; r++) for (let c = 0; c < C; c++) {
      const b = r > 0 ? d.bits[p * porPeriodo + (r - 1) * C + c] : 1;
      const f = f32(1 + d.delta * b * meia);
      pintar(c, r, (v) => Math.min(1, f32(v * f)));
    }
  } else {
    const k = Math.floor(n / d.periodo);
    if (k >= d.simbolos.length) return;
    const f = f32(1 + d.delta * d.simbolos[k] * meia);
    for (let i = 0; i < lin.length; i++) lin[i] = Math.min(1, f32(lin[i] * f));
  }
}

async function transmitirTela(rd) {
  palco.preparar(await api(`/api/pagina?modo=${rd.modo}&semente=${rd.semente}`));
  await esperarFase(rd.id, ["gravando"], 120000, () => status("Esperando o celular achar a tela…", "Aponte a câmera para o monitor até os quatro quadrados magenta aparecerem no visor."));
  status(`Transmitindo ${rd.modo} pela tela…`, `${rd.duracao.toFixed(1)} s`);
  const vigia = setInterval(() => parar && palco.fim && palco.fim(), 100);
  await palco.transmitir();
  clearInterval(vigia);
}

document.addEventListener("keydown", (e) => {
  if (e.key === "Escape" && rodando) parar = true;
});

// ----- série de rodadas -----

async function medir() {
  if (rodando) {
    parar = true;
    return;
  }
  const modo = $("#modo").value;
  const n = Math.max(1, Math.round(numero("#repeticoes")));
  const cond = lerCondicao();
  parar = false;
  rodando = true;
  $("#medir").textContent = "Parar";
  $("#medir").classList.add("parar");
  // Áudio e tela cheia precisam nascer do clique.
  if (canal === "som") {
    audio = audio || new AudioContext();
    audio.resume();
  } else {
    palco.abrir();
  }
  let ok = 0;
  try {
    for (let i = 0; i < n && !parar; i++) {
      const rd = await postar("/api/rodada", { canal, modo, condicao: cond });
      const pre = `Rodada ${i + 1} de ${n}`;
      status(pre, `semente ${rd.semente}`);
      if (canal === "som") await tocar(rd);
      else await transmitirTela(rd);
      if (parar) break;
      const perdidos = canal === "tela" ? palco.perdidos : 0;
      await postar(`/api/rodada/fim?id=${rd.id}&perdidos=${perdidos}`);
      status(`${pre}: processando a captura…`, "decodificando e simulando a mesma condição");
      const fim = await esperarFase(rd.id, ["pronto", "falhou"], 600000);
      if (fim.fase === "falhou") status(`${pre}: falhou`, fim.falha);
      else if (fim.real.sucesso) ok++;
      await carregar();
    }
    status(parar ? "Parado." : "Série concluída.", `${ok} de ${n} rodadas decodificadas`);
  } catch (e) {
    status("Interrompido.", e.message);
  } finally {
    if (parar || estado.rodada) await postar("/api/rodada/cancelar").catch(() => {});
    if (canal === "tela") palco.fechar();
    rodando = false;
    $("#medir").textContent = "Medir";
    $("#medir").classList.remove("parar");
  }
}
$("#medir").addEventListener("click", medir);

// ----- resultados -----

const pct = (v) => (100 * v).toLocaleString("pt-BR", { maximumFractionDigits: 1 }) + "%";

function descreverCondicao(r) {
  const c = r.condicao;
  const d = `${c.distancia.toLocaleString("pt-BR")} m`;
  if (r.canal === "som") return `${d}, ${c.ambiente}, ${c.nivelDB} dB, ${c.alto}`;
  const partes = [d];
  if (c.angulo) partes.push(`${c.angulo}°`);
  partes.push(`${c.lux || 300} lux`);
  if (c.filtro) partes.push("película");
  return partes.join(", ");
}

function escapar(s) {
  return String(s ?? "").replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));
}

async function carregar() {
  const regs = await api("/api/ensaios");
  regs.sort((a, b) => b.quando.localeCompare(a.quando));
  $("#linhas").innerHTML = regs
    .map(
      (r) => `<tr>
    <td>${new Date(r.quando).toLocaleString("pt-BR", { dateStyle: "short", timeStyle: "short" })}</td>
    <td>${r.canal} · ${r.modo}</td>
    <td>${escapar(descreverCondicao(r))}${r.condicao.nota ? `<br><span class="dica">${escapar(r.condicao.nota)}</span>` : ""}</td>
    <td class="${r.real.sucesso ? "sim" : "nao"}">${r.real.sucesso ? "decodificou" : escapar(r.real.etapa)}</td>
    <td class="num">${pct(r.real.erro)}</td>
    <td class="num">${pct(r.previsto.taxaSucesso)} ok</td>
    <td class="num">${pct(r.previsto.erro)}</td>
    <td class="dica">${escapar(r.real.detalhe)}</td>
    <td><button class="apagar" data-id="${r.id}" title="Apagar rodada">×</button></td>
  </tr>`
    )
    .join("");
  document.querySelectorAll(".apagar").forEach((b) =>
    b.addEventListener("click", async () => {
      if (!confirm("Apagar esta rodada e a captura dela?")) return;
      await api(`/api/ensaios/${b.dataset.id}`, { method: "DELETE" });
      carregar();
    })
  );
  desenharGrafico(regs);
}

function desenharGrafico(regs) {
  const svg = $("#grafico");
  const W = 420, H = 380, m = { e: 52, d: 16, t: 14, b: 44 };
  const x = (v) => m.e + v * (W - m.e - m.d);
  const y = (v) => H - m.b - v * (H - m.t - m.b);
  let s = "";
  for (const t of [0, 0.25, 0.5, 0.75, 1]) {
    s += `<line x1="${x(0)}" x2="${x(1)}" y1="${y(t)}" y2="${y(t)}" stroke="#2a2a30"/>`;
    s += `<text x="${x(0) - 8}" y="${y(t) + 4}" fill="#9b9ba3" font-size="11" text-anchor="end">${t * 100}%</text>`;
    s += `<text x="${x(t)}" y="${y(0) + 18}" fill="#9b9ba3" font-size="11" text-anchor="middle">${t * 100}%</text>`;
  }
  s += `<line x1="${x(0)}" y1="${y(0)}" x2="${x(1)}" y2="${y(1)}" stroke="#6f6f77" stroke-dasharray="4 4"/>`;
  s += `<text x="${(x(0) + x(1)) / 2}" y="${H - 6}" fill="#9b9ba3" font-size="12" text-anchor="middle">erro previsto pela simulação</text>`;
  s += `<text transform="translate(14 ${(y(0) + y(1)) / 2}) rotate(-90)" fill="#9b9ba3" font-size="12" text-anchor="middle">erro medido</text>`;
  regs.forEach((r, i) => {
    const cx = x(Math.min(1, r.previsto.erro)), cy = y(Math.min(1, r.real.erro));
    const cor = r.canal === "som" ? "var(--som)" : "var(--tela)";
    const pint = r.real.sucesso ? `fill="${cor}"` : `fill="none" stroke="${cor}" stroke-width="1.6"`;
    s += r.canal === "som" ? `<circle data-i="${i}" cx="${cx}" cy="${cy}" r="5" ${pint}/>` : `<rect data-i="${i}" x="${cx - 4.5}" y="${cy - 4.5}" width="9" height="9" ${pint}/>`;
  });
  if (!regs.length) s += `<text x="${(x(0) + x(1)) / 2}" y="${(y(0) + y(1)) / 2}" fill="#6f6f77" font-size="13" text-anchor="middle">nenhuma rodada ainda</text>`;
  svg.innerHTML = s;
  const dica = $("#dica-grafico");
  svg.querySelectorAll("[data-i]").forEach((el) => {
    el.addEventListener("mousemove", (e) => {
      const r = regs[+el.dataset.i];
      dica.innerHTML = `<b>${r.canal} · ${r.modo}</b>, ${escapar(descreverCondicao(r))}<br>medido: ${pct(r.real.erro)} (${r.real.sucesso ? "decodificou" : escapar(r.real.etapa)})<br>previsto: ${pct(r.previsto.erro)}, ${pct(r.previsto.taxaSucesso)} das simulações decodificam`;
      dica.style.display = "block";
      dica.style.left = e.clientX + 14 + "px";
      dica.style.top = e.clientY + 14 + "px";
    });
    el.addEventListener("mouseleave", () => (dica.style.display = "none"));
  });
}

async function iniciar() {
  const info = await api("/api/info");
  const urls = info.celular || [];
  $("#urls").innerHTML = urls.length
    ? `<code>${escapar(urls[0])}</code>` +
      (urls.length > 1 ? `<p class="dica">Se não abrir, tente outra rede da máquina: ${urls.slice(1).map(escapar).join(" · ")}</p>` : "")
    : '<p class="dica">Nenhuma rede local encontrada.</p>';
  carregar();
}
iniciar();
