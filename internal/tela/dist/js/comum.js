// comum.js — ponte com o Go (window.go.janelas.App, padrão Orby), navegação e utilidades.

async function chamar(metodo, ...args) {
  const app = window.go && window.go.janelas && window.go.janelas.App;
  if (!app || typeof app[metodo] !== 'function') {
    throw new Error('ponte Go indisponível para "' + metodo + '"');
  }
  return app[metodo](...args);
}

// ---- Estado compartilhado ----
const estado = {
  categorias: [],
  mercados: [],
  produtos: [],
  grupos: [],
  mesAtual: '',
  compraEditando: null,
  linhaNovoProduto: null,
};

async function recarregarBase() {
  [estado.categorias, estado.mercados] = await Promise.all([
    chamar('ListarCategorias'), chamar('ListarMercados'),
  ]);
  estado.produtos = await chamar('ListarProdutos', '');
  estado.grupos = await chamar('ListarGrupos', '');
  atualizarBadgeRevisao();
}

async function atualizarBadgeRevisao() {
  const n = await chamar('PendentesDeRevisao');
  const badge = document.getElementById('badge-revisao');
  badge.style.display = n > 0 ? '' : 'none';
  badge.textContent = n > 0 ? String(n) : '';
}

// ---- Navegação ----
async function switchPage(nome) {
  document.querySelectorAll('.page').forEach(p => p.classList.remove('active'));
  document.getElementById('page-' + nome).classList.add('active');
  document.querySelectorAll('.nav-btn').forEach(b =>
    b.classList.toggle('active', b.dataset.page === nome));
  if (nome === 'principal') await carregarDashboard();
  if (nome === 'analises') await carregarAnalises();
  if (nome === 'compras') await carregarCompras();
  if (nome === 'produtos') await carregarProdutos();
  if (nome === 'mercados') await carregarMercados();
  if (nome === 'configuracoes') await carregarConfig();
}

// ---- Dinheiro (centavos inteiros, sempre) ----
function fmtBRL(centavos) {
  return (centavos / 100).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' });
}
function reaisParaCentavos(texto) {
  let s = String(texto).trim();
  // "1.234,56" → ponto é milhar; "5.20" ou "5,20" → decimal.
  if (s.includes(',')) s = s.replace(/\./g, '').replace(',', '.');
  else if (/^\d{1,3}(\.\d{3})+$/.test(s)) s = s.replace(/\./g, ''); // "1.234" = milhar, não 1,234
  const n = parseFloat(s);
  return Number.isFinite(n) ? Math.round(n * 100) : 0;
}
// numeroDecimal lê quantidade do jeito que se digita: com vírgula, ela é o decimal
// ("1,5", "2,035"; ponto vira milhar); sem vírgula, o ponto é o decimal ("1.5", "2.035").
// Assim "2,035" e "2.035" dão o mesmo 2,035 kg. Inválido vira 0.
function numeroDecimal(texto) {
  let s = String(texto ?? '').trim();
  if (s.includes(',')) s = s.replace(/\./g, '').replace(',', '.');
  const n = parseFloat(s);
  return Number.isFinite(n) ? n : 0;
}
function centavosParaInput(centavos) {
  return (centavos / 100).toFixed(2).replace('.', ',');
}

// ---- Datas ----
function fmtData(iso) {
  if (!iso) return '—';
  const d = new Date(iso);
  if (isNaN(d)) return iso;
  return d.toLocaleDateString('pt-BR') + ' ' + d.toLocaleTimeString('pt-BR', { hour: '2-digit', minute: '2-digit' });
}
function fmtMes(mes) {
  if (!mes) return '';
  const [a, m] = mes.split('-');
  const nomes = ['jan', 'fev', 'mar', 'abr', 'mai', 'jun', 'jul', 'ago', 'set', 'out', 'nov', 'dez'];
  return nomes[parseInt(m, 10) - 1] + '/' + a;
}
function agoraLocal() {
  const d = new Date();
  const p = n => String(n).padStart(2, '0');
  return d.getFullYear() + '-' + p(d.getMonth() + 1) + '-' + p(d.getDate()) + 'T' + p(d.getHours()) + ':' + p(d.getMinutes());
}

// ---- Busca sem acento (combobox de produtos) ----
function normBusca(s) {
  return String(s || '').normalize('NFD').replace(/[\u0300-\u036f]/g, '').toLowerCase().trim();
}

// ---- HTML seguro ----
function esc(s) {
  return String(s ?? '').replace(/[&<>"']/g, c =>
    ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
}

// ---- Toasts ----
function toast(msg, tipo = 'ok', ms = 4200) {
  const el = document.createElement('div');
  el.className = 'toast ' + (tipo === 'ok' ? '' : tipo);
  el.textContent = msg;
  document.getElementById('toasts').appendChild(el);
  setTimeout(() => el.remove(), ms);
}

// Rede de segurança: erro do Go num handler sem try/catch (promise rejeitada) vira toast
// em vez de sumir no console.
window.addEventListener('unhandledrejection', e => {
  toast(String(e.reason && e.reason.message ? e.reason.message : e.reason), 'erro', 8000);
});

// ---- Modais ----
function abrirModal(id) { document.getElementById(id).style.display = 'flex'; }
function fecharModal(id) { document.getElementById(id).style.display = 'none'; }

let confirmResolver = null;
function confirmar(msg) {
  document.getElementById('confirm-msg').textContent = msg;
  abrirModal('modal-confirm');
  return new Promise(res => { confirmResolver = res; });
}
function responderConfirm(v) {
  fecharModal('modal-confirm');
  if (confirmResolver) { confirmResolver(v); confirmResolver = null; }
}

// ---- Carregando ----
function carregando(sim, texto) {
  document.getElementById('overlay-carregando').style.display = sim ? 'flex' : 'none';
  if (texto) document.getElementById('carregando-texto').textContent = texto;
}

// ---- Selects comuns ----
function opcoesCategorias(selecionado) {
  return '<option value="0">— sem categoria —</option>' + estado.categorias.map(c =>
    `<option value="${c.id}" ${c.id === selecionado ? 'selected' : ''}>${esc(c.nome)}</option>`).join('');
}
function opcoesMercados(selecionado) {
  return '<option value="0">— sem mercado —</option>' + estado.mercados.map(m =>
    `<option value="${m.id}" ${m.id === selecionado ? 'selected' : ''}>${esc(m.apelido || m.nome)}</option>`).join('');
}
function nomeCategoria(id) {
  const c = estado.categorias.find(c => c.id === id);
  return c ? c.nome : 'Sem categoria';
}
function corCategoria(id) {
  const c = estado.categorias.find(c => c.id === id);
  return c ? c.cor : '#94a3b8';
}

// ---- Drag & drop / colar foto (página Compras) ----
document.addEventListener('DOMContentLoaded', () => {
  const dz = document.getElementById('dropzone');
  ['dragenter', 'dragover'].forEach(ev => dz.addEventListener(ev, e => {
    e.preventDefault(); dz.classList.add('arrastando');
  }));
  ['dragleave', 'drop'].forEach(ev => dz.addEventListener(ev, e => {
    e.preventDefault(); dz.classList.remove('arrastando');
  }));
  dz.addEventListener('drop', e => {
    const arq = e.dataTransfer.files && e.dataTransfer.files[0];
    if (arq) importarArquivo(arq);
  });
  document.addEventListener('paste', e => {
    const emCompras = document.getElementById('page-compras').classList.contains('active');
    const emEditor = document.getElementById('page-editor').classList.contains('active');
    if (!emCompras && !emEditor) return;
    for (const item of e.clipboardData.items) {
      if (item.type.startsWith('image/')) {
        importarArquivo(item.getAsFile());
        return;
      }
    }
    // HTML da consulta SEFAZ colado direto na tela Compras (fora de campos de texto):
    // importa na hora, sem passar pelo modal.
    if (!emCompras) return;
    const alvo = e.target;
    if (alvo && /^(INPUT|TEXTAREA|SELECT)$/.test(alvo.tagName)) return;
    const texto = e.clipboardData.getData('text/plain');
    if (texto && texto.length > 300 && /<html|<!doctype|Qtde total de|id="tabResult"/i.test(texto)) {
      e.preventDefault();
      importarHTMLDireto(texto);
    }
  });
});