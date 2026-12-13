"use strict";

// Receptor no celular: acompanha o painel e, a cada rodada, grava o microfone (som) ou
// endireita os quadros da câmera pela posição dos marcadores magenta (tela) e envia tudo ao
// computador. Mesma conta de calibracao.AcharMarcadores e calibracao.Endireitar.

const $ = (s) => document.querySelector(s);
const dormir = (ms) => new Promise((r) => setTimeout(r, ms));
const MARCADORES = [[-7, -7], [199, -7], [-7, 115], [199, 115]];
const LT = 192, AT = 108;

let estado = { rodada: null };
let ativo = false;
let tratada = null;

function fase(texto, detalhe) {
  $("#fase").textContent = texto;
  if (detalhe !== undefined) $("#detalhe").textContent = detalhe;
}

async function api(caminho, opcoes) {
  const r = await fetch(caminho, opcoes);
  if (!r.ok) throw new Error((await r.text()) || r.statusText);
  return r.headers.get("Content-Type")?.includes("json") ? r.json() : r;
}

// ----- acompanhamento do painel -----

async function acompanhar() {
  for (;;) {
    try {
      estado = await api("/api/estado?quem=celular");
      $("#chip-painel").className = "chip ok";
      $("#chip-painel").textContent = "painel conectado";
      const r = estado.rodada;
      if (ativo && r && r.fase === "aguardando" && r.id !== tratada) {
        tratada = r.id;
        executar(r).catch((e) => fase("Erro na rodada.", e.message));
      }
    } catch (e) {
      $("#chip-painel").className = "chip";
      $("#chip-painel").textContent = "sem painel";
    }
    await dormir(250);
  }
}
acompanhar();

// Espera a rodada chegar a uma das fases; falha se ela for cancelada.
async function esperar(id, fases, limite) {
  const fim = Date.now() + limite;
  while (Date.now() < fim) {
    const r = estado.rodada;
    if (!r || r.id !== id) throw new Error("a rodada foi cancelada no painel");
    if (fases.includes(r.fase)) return r;
    await dormir(100);
  }
  throw new Error("tempo esgotado");
}

// ----- captura -----

let fluxo, audio, video, trilha;
let pedacos = null; // amostras de áudio enquanto grava
let quadros = null; // quadros de tela endireitados enquanto grava
let travado = 0; // quadros seguidos com os quatro marcadores
let homografia = null;

$("#ativar").addEventListener("click", async () => {
  try {
    fluxo = await navigator.mediaDevices.getUserMedia({
      audio: { echoCancellation: false, noiseSuppression: false, autoGainControl: false, channelCount: 1 },
      video: { facingMode: { ideal: "environment" }, width: { ideal: 1280 }, height: { ideal: 720 }, frameRate: { ideal: 30 } },
    });
  } catch (e) {
    fase("Sem acesso ao microfone ou à câmera.", e.message + ". A página precisa ser aberta por https e com permissão.");
    return;
  }
  audio = new AudioContext();
  await audio.resume();
  const fonte = audio.createMediaStreamSource(new MediaStream(fluxo.getAudioTracks()));
  const proc = audio.createScriptProcessor(4096, 1, 1);
  proc.onaudioprocess = (e) => {
    if (pedacos) pedacos.push(new Float32Array(e.inputBuffer.getChannelData(0)));
  };
  fonte.connect(proc);
  proc.connect(audio.destination);

  video = $("#video");
  video.srcObject = new MediaStream(fluxo.getVideoTracks());
  trilha = fluxo.getVideoTracks()[0];
  await video.play();
  iniciarQuadros();
  try {
    await navigator.wakeLock?.request("screen");
  } catch (e) {}
  ativo = true;
  $("#ativar").hidden = true;
  fase("Pronto. Esperando o painel.", `Microfone a ${audio.sampleRate} Hz. Para a tela, aponte a câmera para o monitor.`);
});

// ----- câmera: marcadores e endireitamento -----

const tela = document.createElement("canvas");
const tctx = tela.getContext("2d", { willReadFrequently: true });

function iniciarQuadros() {
  const porQuadro = (agora, meta) => {
    processar(meta && meta.mediaTime !== undefined ? meta.mediaTime : video.currentTime);
    agendar();
  };
  let ultimoTempo = -1;
  const agendar = () => {
    if (video.requestVideoFrameCallback) video.requestVideoFrameCallback(porQuadro);
    else
      requestAnimationFrame(() => {
        if (video.currentTime !== ultimoTempo) {
          ultimoTempo = video.currentTime;
          processar(video.currentTime);
        }
        agendar();
      });
  };
  agendar();
}

function processar(t) {
  const vw = video.videoWidth, vh = video.videoHeight;
  if (!vw) return;
  const k = 640 / Math.max(vw, vh);
  const W = Math.round(vw * k), H = Math.round(vh * k);
  if (tela.width !== W || tela.height !== H) {
    tela.width = W;
    tela.height = H;
  }
  tctx.drawImage(video, 0, 0, W, H);
  const img = tctx.getImageData(0, 0, W, H);
  const achados = acharMarcadores(img);
  if (achados) {
    homografia = homografiaDe(MARCADORES, achados);
    travado = homografia ? travado + 1 : 0;
  } else {
    travado = 0;
  }
  desenharSobre(achados, W, H);
  if (quadros && homografia) quadros.push({ t, pix: endireitar(img, homografia) });
}

function magenta(r, g, b) {
  const mn = Math.min(r, b);
  return r > 110 && b > 100 && g < 0.6 * mn && mn - g > 50;
}

function acharMarcadores(img) {
  const { data, width: W, height: H } = img;
  let sx = 0, sy = 0, n = 0;
  for (let y = 0, i = 0; y < H; y++) for (let x = 0; x < W; x++, i += 4) {
    if (magenta(data[i], data[i + 1], data[i + 2])) {
      sx += x;
      sy += y;
      n++;
    }
  }
  if (n < 16) return null;
  const cx = sx / n, cy = sy / n;
  const q = [[0, 0, 0], [0, 0, 0], [0, 0, 0], [0, 0, 0]];
  for (let y = 0, i = 0; y < H; y++) for (let x = 0; x < W; x++, i += 4) {
    if (!magenta(data[i], data[i + 1], data[i + 2])) continue;
    const k = (x > cx ? 1 : 0) + (y > cy ? 2 : 0);
    q[k][0] += x + 0.5;
    q[k][1] += y + 0.5;
    q[k][2]++;
  }
  if (q.some((v) => v[2] < 4)) return null;
  return q.map((v) => [v[0] / v[2], v[1] / v[2]]);
}

function homografiaDe(o, d) {
  const A = [];
  for (let i = 0; i < 4; i++) {
    const [x, y] = o[i], [u, v] = d[i];
    A.push([x, y, 1, 0, 0, 0, -u * x, -u * y, u]);
    A.push([0, 0, 0, x, y, 1, -v * x, -v * y, v]);
  }
  for (let c = 0; c < 8; c++) {
    let p = c;
    for (let r = c + 1; r < 8; r++) if (Math.abs(A[r][c]) > Math.abs(A[p][c])) p = r;
    if (Math.abs(A[p][c]) < 1e-12) return null;
    [A[c], A[p]] = [A[p], A[c]];
    for (let r = 0; r < 8; r++) {
      if (r === c) continue;
      const f = A[r][c] / A[c][c];
      for (let k = c; k < 9; k++) A[r][k] -= f * A[c][k];
    }
  }
  const h = [];
  for (let i = 0; i < 8; i++) h.push(A[i][8] / A[i][i]);
  h.push(1);
  return h;
}

function endireitar(img, h) {
  const { data, width: W, height: H } = img;
  const out = new Uint8Array(LT * AT);
  const l = (x, y) => {
    const i = 4 * (y * W + x);
    return 0.2126 * data[i] + 0.7152 * data[i + 1] + 0.0722 * data[i + 2];
  };
  for (let vy = 0; vy < AT; vy++) {
    for (let vx = 0; vx < LT; vx++) {
      const X = vx + 0.5, Y = vy + 0.5;
      const w = h[6] * X + h[7] * Y + h[8];
      let x = (h[0] * X + h[1] * Y + h[2]) / w - 0.5;
      let y = (h[3] * X + h[4] * Y + h[5]) / w - 0.5;
      x = Math.max(0, Math.min(W - 1.001, x));
      y = Math.max(0, Math.min(H - 1.001, y));
      const x0 = Math.floor(x), y0 = Math.floor(y), fx = x - x0, fy = y - y0;
      const a = l(x0, y0) * (1 - fx) + l(x0 + 1, y0) * fx;
      const b = l(x0, y0 + 1) * (1 - fx) + l(x0 + 1, y0 + 1) * fx;
      out[vy * LT + vx] = Math.round(a * (1 - fy) + b * fy);
    }
  }
  return out;
}

function desenharSobre(achados, W, H) {
  const c = $("#sobre");
  if (c.width !== W || c.height !== H) {
    c.width = W;
    c.height = H;
  }
  const ctx = c.getContext("2d");
  ctx.clearRect(0, 0, W, H);
  if (achados) {
    ctx.strokeStyle = "#ff57bb";
    ctx.lineWidth = 3;
    ctx.beginPath();
    for (const i of [0, 1, 3, 2, 0]) ctx.lineTo(achados[i][0], achados[i][1]);
    ctx.stroke();
  }
  $("#marcadores").textContent = achados ? "Tela encontrada: os quatro marcadores estão no visor." : "Procurando os quatro quadrados magenta da tela…";
}

// ----- rodadas -----

async function executar(r) {
  if (r.canal === "som") await rodadaSom(r);
  else await rodadaTela(r);
  fase("Enviando a captura…", "");
  const fim = await esperar(r.id, ["pronto", "falhou"], 600000).catch(() => null);
  if (fim && fim.fase === "pronto") {
    const ok = fim.real.sucesso;
    $("#ultima").innerHTML = `${fim.canal} · ${fim.modo}, semente ${fim.semente}: <b class="${ok ? "sim" : "nao"}">${ok ? "decodificou" : fim.real.etapa}</b>, erro ${(100 * fim.real.erro).toFixed(1)}%`;
  } else if (fim) {
    $("#ultima").textContent = "Falhou: " + fim.falha;
  }
  fase("Pronto. Esperando o painel.", "");
}

async function enviar(r, corpo, params) {
  const q = new URLSearchParams({ id: r.id, ...params });
  await api(`/api/rodada/captura?${q}`, { method: "POST", headers: { "Content-Type": "application/octet-stream" }, body: corpo });
}

async function rodadaSom(r) {
  pedacos = [];
  fase("Gravando o som…", `${r.modo}, ${r.duracao.toFixed(1)} s`);
  try {
    await api(`/api/rodada/gravando?id=${r.id}`, { method: "POST" });
    await esperar(r.id, ["fim"], (r.duracao + 30) * 1000);
    await dormir(800);
  } finally {
    const p = pedacos;
    pedacos = null;
    if (estado.rodada && estado.rodada.id === r.id) {
      const total = p.reduce((s, x) => s + x.length, 0);
      const x = new Float32Array(total);
      let o = 0;
      for (const v of p) {
        x.set(v, o);
        o += v.length;
      }
      await enviar(r, x.buffer, { taxa: audio.sampleRate });
    }
  }
}

async function rodadaTela(r) {
  fase("Procurando a tela…", "Aponte a câmera para o monitor. A gravação começa sozinha quando os quatro marcadores ficarem firmes.");
  const limite = Date.now() + 110000;
  while (travado < 10) {
    if (Date.now() > limite) throw new Error("não achei os marcadores");
    if (!estado.rodada || estado.rodada.id !== r.id) throw new Error("a rodada foi cancelada no painel");
    await dormir(100);
  }
  quadros = [];
  fase("Gravando a tela…", `${r.modo}, ${r.duracao.toFixed(1)} s. Segure firme.`);
  try {
    await api(`/api/rodada/gravando?id=${r.id}`, { method: "POST" });
    await esperar(r.id, ["fim"], (r.duracao + 60) * 1000);
  } finally {
    const qs = quadros;
    quadros = null;
    if (qs.length && estado.rodada && estado.rodada.id === r.id) {
      const bloco = 4 + LT * AT;
      const buf = new ArrayBuffer(bloco * qs.length);
      const dv = new DataView(buf);
      const t0 = qs[0].t;
      qs.forEach((q, i) => {
        dv.setFloat32(i * bloco, q.t - t0, true);
        new Uint8Array(buf, i * bloco + 4, LT * AT).set(q.pix);
      });
      const params = {};
      const s = trilha.getSettings ? trilha.getSettings() : {};
      // exposureTime vem em unidades de 100 microssegundos (Image Capture).
      if (s.exposureTime) params.exposicao = s.exposureTime / 10000;
      await enviar(r, buf, params);
    }
  }
}
