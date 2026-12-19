// compras.js — lista, importação de foto e o editor de revisão/confirmação.

let comprasMes = '';

async function carregarCompras() {
  const meses = await chamar('Meses');
  const sel = document.getElementById('compras-mes');
  sel.innerHTML = '<option value="">Todas</option>' + meses.map(m =>
    `<option value="${m}" ${m === comprasMes ? 'selected' : ''}>${fmtMes(m)}</option>`).join('');
  comprasMes = sel.value;

  const pendentes = await chamar('PendentesDeRevisao');
  const aviso = document.getElementById('aviso-revisao');
  aviso.style.display = pendentes > 0 ? '' : 'none';
  aviso.textContent = `⚠ ${pendentes} compra(s) aguardando revisão — abra, confira os itens e confirme.`;

  const lista = await chamar('ListarCompras', comprasMes);
  const el = document.getElementById('tabela-compras');
  if (!lista || !lista.length) {
    el.innerHTML = '<div class="vazio">Nenhuma compra ainda. Importe a foto de uma nota ou crie uma compra manual.</div>';
    return;
  }
  el.innerHTML = `<div class="tabela-wrap"><table class="tabela">
    <thead><tr><th>Data</th><th>Mercado</th><th class="num">Total</th><th class="num">Itens</th><th>Origem</th><th>Status</th></tr></thead>
    <tbody>${lista.map(c => `
      <tr class="clicavel" onclick="abrirCompra(${c.id})">
        <td>${fmtData(c.data)}</td>
        <td>${esc(c.mercado_nome || '—')}</td>
        <td class="num">${fmtBRL(c.total_centavos)}</td>
        <td class="num">${c.num_itens}</td>
        <td><span class="badge badge-origem">${esc(c.origem)}</span></td>
        <td><span class="badge ${c.status === 'confirmed' ? 'badge-confirmed' : 'badge-review'}">${c.status === 'confirmed' ? 'confirmada' : 'revisar'}</span></td>
      </tr>`).join('')}
    </tbody></table></div>`;
}

document.addEventListener('DOMContentLoaded', () => {
  document.getElementById('compras-mes').addEventListener('change', e => {
    comprasMes = e.target.value;
    carregarCompras();
  });
});

// ---- Importação de foto ----
// A foto é re-encodada em PNG via canvas: resolve HEIC (iPhone)/WebP e reduz fotos gigantes.
// O QR é lido localmente pelo Go; nenhuma IA vê a foto.
function prepararImagem(arq) {
  return new Promise((res, rej) => {
    const url = URL.createObjectURL(arq);
    const img = new Image();
    img.onload = () => {
      const max = 2400;
      const k = Math.min(1, max / Math.max(img.naturalWidth, img.naturalHeight));
      const w = Math.round(img.naturalWidth * k), h = Math.round(img.naturalHeight * k);
      const cv = document.createElement('canvas');
      cv.width = w; cv.height = h;
      cv.getContext('2d').drawImage(img, 0, 0, w, h);
      URL.revokeObjectURL(url);
      res(cv.toDataURL('image/png'));
    };
    img.onerror = () => { URL.revokeObjectURL(url); rej(new Error('Não consegui abrir a imagem')); };
    img.src = url;
  });
}

async function importarArquivo(arq) {
  if (!arq) return;
  if (!arq.type.startsWith('image/')) { toast('O arquivo precisa ser uma imagem.', 'erro'); return; }
  carregando(true, 'Lendo o QR da nota (local, sem IA)…');
  try {
    const dataUrl = await prepararImagem(arq);
    const r = await chamar('ImportarFoto', dataUrl, arq.name || 'foto');
    await tratarImportacao(r);
  } catch (e) {
    toast(String(e), 'erro', 8000);
  } finally {
    carregando(false);
  }
}

async function tratarImportacao(r) {
  if (r.compra) {
    await recarregarBase();
    abrirEditor(r.compra, r.aviso_ia);
    toast('Nota importada! Revise os itens e confirme.', 'info');
    if (r.aviso) toast(r.aviso, 'info', 9000); // ex.: nota sem data de emissão
  } else if (r.precisa_manual) {
    estado.falhaQR = r;
    document.getElementById('falha-qr-msg').textContent = r.aviso;
    document.getElementById('falha-qr-navegador').style.display = r.url_consulta ? '' : 'none';
    abrirModal('modal-falha-qr');
  } else if (r.aviso) {
    toast(r.aviso, 'info', 8000);
  }
}

function abrirModalChave() {
  document.getElementById('chave-impressa').value = (estado.falhaQR && estado.falhaQR.chave) || '';
  abrirModal('modal-chave');
}

async function importarPorChave() {
  const texto = document.getElementById('chave-impressa').value;
  carregando(true, 'Consultando a SEFAZ…');
  try {
    const r = await chamar('ImportarTextoEntrada', texto);
    fecharModal('modal-chave');
    await tratarImportacao(r);
  } catch (e) {
    toast(String(e), 'erro', 8000);
  } finally {
    carregando(false);
  }
}

function abrirConsultaFalha() {
  chamar('AbrirConsulta', estado.falhaQR.url_consulta).catch(e => toast(String(e), 'erro'));
}

// abrirColarHTML(manterContexto): o botão direto da barra limpa o contexto de falha de
// QR anterior; vindo do modal de falha, preserva chave/URL para reaproveitar no dedup.
function abrirColarHTML(manterContexto) {
  if (!manterContexto) estado.falhaQR = null;
  fecharModal('modal-falha-qr');
  document.getElementById('html-colado').value = '';
  abrirModal('modal-html');
}

// Colagem direta de HTML na tela Compras (⌘V fora de campos): importa sem modal.
async function importarHTMLDireto(html) {
  carregando(true, 'Processando o HTML colado…');
  try {
    const r = await chamar('ImportarHTML', html, '', '');
    await tratarImportacao(r);
  } catch (e) {
    toast(String(e), 'erro', 8000);
  } finally {
    carregando(false);
  }
}

async function importarHTMLColado() {
  const html = document.getElementById('html-colado').value;
  if (!html.trim()) { toast('Cole o HTML da página de consulta.', 'erro'); return; }
  carregando(true, 'Processando o HTML da consulta…');
  try {
    const f = estado.falhaQR || {};
    const r = await chamar('ImportarHTML', html, f.chave || '', f.url_consulta || '');
    fecharModal('modal-html');
    if (r.compra) {
      await recarregarBase();
      abrirEditor(r.compra, r.aviso_ia);
      toast('Itens extraídos do HTML! Revise e confirme.', 'info');
      if (r.aviso) toast(r.aviso, 'info', 9000);
    } else if (r.aviso) {
      toast(r.aviso, 'info', 8000);
    }
  } catch (e) {
    toast(String(e), 'erro', 8000);
  } finally {
    carregando(false);
  }
}

// ---- Editor ----
async function abrirCompra(id) {
  const compra = await chamar('ObterCompra', id);
  abrirEditor(compra);
}

function novaCompraManual() {
  abrirEditor({
    novo: true, id: 0, mercado_id: 0, data: agoraLocal(), total_centavos: 0,
    desconto_centavos: 0, forma_pagamento: '', chave_acesso: '', origem: 'manual',
    status: 'review', caminho_imagem: '', observacoes: '', itens: [itemVazio()],
  });
}

function itemVazio() {
  return {
    id: 0, produto_id: 0, produto_nome: '', nome_bruto: '', quantidade: 1,
    unidade: 'un', preco_unitario_centavos: 0, total_centavos: 0, categoria_id: 0,
    grupo_id: 0, novo_grupo_nome: '', novo_pack_size: 0, novo_pack_unit: '', novo_essencial: true,
  };
}

function abrirEditor(compra, statusIA) {
  estado.compraEditando = compra;
  compra.itens = compra.itens && compra.itens.length ? compra.itens : [itemVazio()];
  const statusEl = document.getElementById('editor-status-ia');
  statusEl.style.display = statusIA ? '' : 'none';
  statusEl.textContent = statusIA ? '🤖 ' + statusIA : '';
  document.getElementById('ed-sugerir').style.display = compra.novo ? 'none' : '';
  document.getElementById('ed-reprocessar').style.display =
    (!compra.novo && compra.extracao_bruta) ? '' : 'none';
  document.getElementById('editor-titulo').textContent =
    compra.novo ? 'Nova compra manual' : (compra.status === 'review' ? 'Revisar compra' : 'Compra confirmada');
  document.getElementById('editor-salvar').textContent =
    compra.novo ? 'Salvar compra' : (compra.status === 'review' ? 'Confirmar compra' : 'Salvar alterações');
  document.getElementById('editor-excluir').style.display = compra.novo ? 'none' : '';
  document.getElementById('ed-mercado').innerHTML = opcoesMercados(compra.mercado_id);
  document.getElementById('ed-data').value = (compra.data || '').slice(0, 16);
  document.getElementById('ed-pagamento').value = compra.forma_pagamento || '';
  document.getElementById('ed-chave').value = compra.chave_acesso || '';
  document.getElementById('ed-obs').value = compra.observacoes || '';

  const nSugestoes = compra.itens.filter(i => i.sugestao_ia).length;
  const avisoIA = document.getElementById('editor-aviso-ia');
  avisoIA.style.display = nSugestoes > 0 ? '' : 'none';
  avisoIA.textContent = `🤖 A IA sugeriu produto/categoria para ${nSugestoes} item(ns) — marcados com o selo IA. Confira antes de confirmar.`;

  const corpo = document.querySelector('#ed-itens tbody');
  corpo.innerHTML = '';
  (compra.itens || []).forEach((it, idx) => corpo.insertAdjacentHTML('beforeend', linhaItem(it, idx)));
  if (!compra.itens || !compra.itens.length) corpo.insertAdjacentHTML('beforeend', linhaItem(itemVazio(), 0));
  atualizarSoma();

  const nota = document.getElementById('editor-nota');
  nota.style.display = 'none';
  if (compra.id > 0 && compra.caminho_imagem) {
    chamar('ImagemDaNota', compra.id).then(url => {
      if (url) { document.getElementById('editor-img').src = url; nota.style.display = ''; }
    }).catch(() => {});
  }
  document.querySelectorAll('.page').forEach(p => p.classList.remove('active'));
  document.getElementById('page-editor').classList.add('active');
  document.querySelectorAll('.nav-btn').forEach(b => b.classList.toggle('active', b.dataset.page === 'compras'));
  estado.snapshotEditor = JSON.stringify(compra);
}

// editorSujo compara o estado atual (incluindo campos do formulário) com o snapshot da
// abertura: Sugerir/Reprocessar recarregam do banco e descartariam edições não salvas.
function editorSujo() {
  const c = estado.compraEditando;
  if (!c || !estado.snapshotEditor) return false;
  const atual = JSON.parse(JSON.stringify(c));
  atual.mercado_id = parseInt(document.getElementById('ed-mercado').value, 10) || 0;
  atual.data = document.getElementById('ed-data').value;
  atual.forma_pagamento = document.getElementById('ed-pagamento').value;
  atual.chave_acesso = document.getElementById('ed-chave').value.trim();
  atual.observacoes = document.getElementById('ed-obs').value;
  return JSON.stringify(atual) !== estado.snapshotEditor;
}

function linhaItem(it, idx) {
  const unidades = ['un', 'kg', 'g', 'L', 'ml'];
  // Unidades da SEFAZ (pt, rl, tp, cj, fr, tb, po, sh, bj, lt…) precisam aparecer no select,
  // senão o navegador mostra a primeira opção e esconde a unidade real.
  if (it.unidade && !unidades.includes(it.unidade)) unidades.unshift(it.unidade);
  const un = unidades.map(u =>
    `<option ${u === it.unidade ? 'selected' : ''}>${u}</option>`).join('');
  const seloIA = it.sugestao_ia
    ? '<span class="badge badge-ia" title="Sugerido pela IA — confira antes de confirmar">IA</span>' : '';
  const catCell = it.produto_id > 0
    ? `<span class="muted"><span class="ponto-cor" style="display:inline-block;background:${esc(it.cor || corCategoria(it.categoria_id))}"></span> ${esc(it.categoria_nome || nomeCategoria(it.categoria_id))}</span>`
    : `<select class="input" onchange="mudarCategoria(${idx},this.value)">${opcoesCategorias(it.categoria_id)}</select>`;
  const valorCombo = it.produto_id > 0
    ? ((estado.produtos.find(p => p.id === it.produto_id) || {}).nome || it.produto_nome || '')
    : (it.novo_produto_nome ? '✨ ' + it.novo_produto_nome : '');
  // Micro-linha da proposta: grupo, embalagem e essencial/extra ajustáveis antes de confirmar.
  let propostaLinha = '';
  if (!it.produto_id && it.novo_produto_nome) {
    const g = it.grupo_id > 0 ? estado.grupos.find(x => x.id === it.grupo_id) : null;
    const grupoNome = g ? g.nome : (it.novo_grupo_nome || '—');
    const emb = it.novo_pack_size > 0
      ? String(it.novo_pack_size).replace('.', ',') + (it.novo_pack_unit || '') : '—';
    const essencial = g ? !!g.essencial : it.novo_essencial !== false;
    propostaLinha = `<div class="proposta-linha" onclick="abrirModalProposta(${idx})" title="Clique para ajustar grupo e embalagem">
      Grupo: <strong>${esc(grupoNome)}</strong> · Emb.: ${esc(emb)} ·
      <span class="badge ${essencial ? 'badge-confirmed' : 'badge-review'}"
        onclick="event.stopPropagation(); alternarEssencialProposta(${idx})"
        title="Clique para alternar essencial/extra">${essencial ? 'Essencial' : 'Extra'}</span>
    </div>`;
  }
  return `<tr data-idx="${idx}">
    <td class="col-nome"><div class="linha-com-selo"><input class="input" value="${esc(it.nome_bruto)}" oninput="mudarItem(${idx},'nome_bruto',this.value)" />${seloIA}</div></td>
    <td class="col-produto"><div class="combo-wrap">
      <input type="text" class="input combo-input" value="${esc(valorCombo)}" placeholder="Buscar produto ou criar..." autocomplete="off"
        onfocus="comboAbrir(${idx})" oninput="comboFiltrar(${idx})" onkeydown="comboTecla(event,${idx})" onblur="comboBlur(${idx})" />
      <div class="combo-lista" style="display:none"></div>
    </div>${propostaLinha}</td>
    <td class="col-cat">${catCell}</td>
    <td class="col-qtd"><input class="input" inputmode="decimal" value="${String(it.quantidade).replace('.', ',')}" oninput="mudarItem(${idx},'quantidade',this.value)" /></td>
    <td class="col-un"><select class="input" onchange="mudarItem(${idx},'unidade',this.value)">${un}</select></td>
    <td class="col-preco"><input class="input" inputmode="decimal" value="${centavosParaInput(it.preco_unitario_centavos)}" oninput="mudarItem(${idx},'preco',this.value)" /></td>
    <td class="col-total"><input class="input" inputmode="decimal" value="${centavosParaInput(it.total_centavos)}" oninput="mudarItem(${idx},'total',this.value)" /></td>
    <td><button class="btn btn-mini btn-danger" onclick="removerLinha(${idx})" title="Remover item">✕</button></td>
  </tr>`;
}

function rerenderLinha(idx) {
  const tr = document.querySelector(`#ed-itens tr[data-idx="${idx}"]`);
  if (tr) tr.outerHTML = linhaItem(estado.compraEditando.itens[idx], idx);
}

function mudarItem(idx, campo, valor) {
  const it = estado.compraEditando.itens[idx];
  if (!it) return;
  if (campo === 'nome_bruto' || campo === 'unidade') {
    it[campo] = valor;
  } else if (campo === 'quantidade') {
    it.quantidade = numeroDecimal(valor);
    // Sem preço unitário, o total digitado é o dado real: não zera (o Go deriva o preço).
    if (it.preco_unitario_centavos > 0) {
      it.total_centavos = Math.round(it.preco_unitario_centavos * it.quantidade);
      sincronizarLinha(idx);
    }
  } else if (campo === 'preco') {
    it.preco_unitario_centavos = reaisParaCentavos(valor);
    // Mesma regra do prepararItem no Go: total = preço × quantidade REAL (0 é respeitado).
    it.total_centavos = Math.round(it.preco_unitario_centavos * it.quantidade);
    sincronizarLinha(idx);
  } else if (campo === 'total') {
    it.total_centavos = reaisParaCentavos(valor);
  }
  atualizarSoma();
}

function sincronizarLinha(idx) {
  const it = estado.compraEditando.itens[idx];
  const tr = document.querySelector(`#ed-itens tr[data-idx="${idx}"]`);
  if (!tr || !it) return;
  tr.querySelector('.col-total input').value = centavosParaInput(it.total_centavos);
}

// ---- Combobox de produto (busca sem acento + criação inline) ----
const comboEstado = {}; // por idx: { opcoes: [...], ativo: i }

function comboElementos(idx) {
  const tr = document.querySelector(`#ed-itens tr[data-idx="${idx}"]`);
  if (!tr) return null;
  return { input: tr.querySelector('.combo-input'), lista: tr.querySelector('.combo-lista') };
}

function comboTexto(idx) {
  const el = comboElementos(idx);
  return el ? el.input.value.replace(/^✨\s*/, '').trim() : '';
}

function comboRestaurarValor(idx) {
  const el = comboElementos(idx);
  const it = estado.compraEditando.itens[idx];
  if (!el || !it) return;
  if (it.produto_id > 0) {
    const p = estado.produtos.find(x => x.id === it.produto_id);
    el.input.value = p ? p.nome : (it.produto_nome || '');
  } else {
    el.input.value = it.novo_produto_nome ? '✨ ' + it.novo_produto_nome : '';
  }
}

function comboAbrir(idx) { comboFiltrar(idx); }

function comboFiltrar(idx) {
  const el = comboElementos(idx);
  if (!el) return;
  const texto = comboTexto(idx);
  const q = normBusca(texto);
  const achados = estado.produtos.filter(p =>
    !q || normBusca(p.nome).includes(q) || (p.aliases || []).some(a => normBusca(a).includes(q))
  ).slice(0, 30); // teto de render por performance
  const exato = q && estado.produtos.some(p => normBusca(p.nome) === q);
  const opcoes = [];
  if (texto && !exato) opcoes.push({ tipo: 'criar', rotulo: `✨ Criar "${texto}" ao confirmar` });
  achados.forEach(p => opcoes.push({ tipo: 'produto', id: p.id, rotulo: p.nome }));
  opcoes.push({ tipo: 'sem', rotulo: '— sem produto —' });
  opcoes.push({ tipo: 'modal', rotulo: '＋ Criar produto completo (modal)…' });
  comboEstado[idx] = { opcoes, ativo: -1 };
  // mousedown com preventDefault: o clique não pode se perder no blur do input.
  el.lista.innerHTML = opcoes.map((o, i) =>
    `<div class="combo-item${o.tipo === 'criar' || o.tipo === 'modal' ? ' combo-item-criar' : ''}" data-i="${i}"
      onmousedown="event.preventDefault(); comboEscolher(${idx},${i})"
      onmouseenter="comboMarcar(${idx},${i})">${esc(o.rotulo)}</div>`).join('');
  el.lista.style.display = '';
}

function comboMarcar(idx, i) {
  const est = comboEstado[idx];
  const el = comboElementos(idx);
  if (!est || !el) return;
  est.ativo = i;
  el.lista.querySelectorAll('.combo-item').forEach(d =>
    d.classList.toggle('ativo', Number(d.dataset.i) === i));
}

function comboTecla(e, idx) {
  const el = comboElementos(idx);
  if (!el) return;
  const est = comboEstado[idx];
  const aberta = el.lista.style.display !== 'none';
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault();
    if (!aberta || !est) { comboFiltrar(idx); return; }
    const n = est.opcoes.length;
    let i = est.ativo + (e.key === 'ArrowDown' ? 1 : -1);
    if (i < 0) i = n - 1;
    if (i >= n) i = 0;
    comboMarcar(idx, i);
    const item = el.lista.querySelector(`.combo-item[data-i="${i}"]`);
    if (item) item.scrollIntoView({ block: 'nearest' });
  } else if (e.key === 'Enter') {
    if (aberta && est && est.ativo >= 0) {
      e.preventDefault();
      comboEscolher(idx, est.ativo);
    }
  } else if (e.key === 'Escape') {
    el.lista.style.display = 'none';
    comboRestaurarValor(idx);
  }
}

function comboEscolher(idx, i) {
  const est = comboEstado[idx];
  const o = est && est.opcoes[i];
  const it = estado.compraEditando.itens[idx];
  if (!o || !it) return;
  if (o.tipo === 'produto') {
    it.produto_id = o.id;
    it.novo_produto_nome = '';
    it.grupo_id = 0; // o grupo vem do produto escolhido (Obter devolve na próxima carga)
    it.novo_grupo_nome = '';
    it.novo_pack_size = 0;
    it.novo_pack_unit = '';
    it.sugestao_ia = false; // o usuário decidiu; não é mais sugestão
    const p = estado.produtos.find(x => x.id === o.id);
    it.categoria_id = 0; // herda a categoria do produto
    it.categoria_nome = p ? p.categoria_nome : '';
    it.cor = p ? corCategoria(p.categoria_id) : '';
    rerenderLinha(idx);
  } else if (o.tipo === 'criar') {
    it.produto_id = 0;
    it.novo_produto_nome = comboTexto(idx);
    it.sugestao_ia = false;
    rerenderLinha(idx);
  } else if (o.tipo === 'sem') {
    it.produto_id = 0;
    it.novo_produto_nome = '';
    it.grupo_id = 0;
    it.novo_grupo_nome = '';
    it.novo_pack_size = 0;
    it.novo_pack_unit = '';
    it.sugestao_ia = false;
    rerenderLinha(idx);
  } else if (o.tipo === 'modal') {
    estado.linhaNovoProduto = idx;
    abrirModalProduto(null, comboTexto(idx) || it.nome_bruto || '');
  }
}

function comboBlur(idx) {
  const el = comboElementos(idx);
  if (!el) return;
  el.lista.style.display = 'none';
  const it = estado.compraEditando.itens[idx];
  if (!it) return;
  if (it.produto_id > 0) {
    // Digitou por cima de um produto já ligado sem escolher outro: restaura o nome.
    comboRestaurarValor(idx);
    return;
  }
  const texto = comboTexto(idx);
  if (!texto) {
    it.novo_produto_nome = '';
    return;
  }
  // Editou o nome proposto (✨) e saiu sem escolher produto existente: vira criação.
  it.novo_produto_nome = texto;
  it.sugestao_ia = false;
  el.input.value = '✨ ' + texto;
}

function mudarCategoria(idx, valor) {
  const it = estado.compraEditando.itens[idx];
  it.categoria_id = parseInt(valor, 10) || 0;
  it.sugestao_ia = false;
  rerenderLinha(idx);
}

// ---- Proposta de grupo/embalagem do item (micro-linha do editor) ----
let linhaProposta = null;

function essencialDaProposta(it) {
  if (it.grupo_id > 0) {
    const g = estado.grupos.find(x => x.id === it.grupo_id);
    return g ? !!g.essencial : true;
  }
  return it.novo_essencial !== false;
}

function abrirModalProposta(idx) {
  const it = estado.compraEditando.itens[idx];
  if (!it) return;
  linhaProposta = idx;
  document.getElementById('proposta-produto-nome').textContent = 'Produto proposto: ✨ ' + it.novo_produto_nome;
  const g = it.grupo_id > 0 ? estado.grupos.find(x => x.id === it.grupo_id) : null;
  document.getElementById('pp-grupo').value = g ? g.nome : (it.novo_grupo_nome || '');
  document.getElementById('pp-grupos').innerHTML = estado.grupos.map(x => `<option value="${esc(x.nome)}"></option>`).join('');
  document.getElementById('pp-pack-size').value = it.novo_pack_size > 0 ? String(it.novo_pack_size) : '';
  document.getElementById('pp-pack-unit').value = it.novo_pack_unit || '';
  document.getElementById('pp-essencial').checked = essencialDaProposta(it);
  abrirModal('modal-proposta');
}

async function alternarEssencialProposta(idx) {
  const it = estado.compraEditando.itens[idx];
  if (!it) return;
  if (it.grupo_id > 0) {
    // Grupo já existente: o essencial é dele (vale para todas as marcas da família).
    await alternarEssencialGrupo(it.grupo_id);
    rerenderLinha(idx);
    return;
  }
  it.novo_essencial = !essencialDaProposta(it);
  rerenderLinha(idx);
}

async function salvarProposta() {
  const it = linhaProposta !== null ? estado.compraEditando.itens[linhaProposta] : null;
  if (!it) { fecharModal('modal-proposta'); return; }
  const nomeGrupo = document.getElementById('pp-grupo').value.trim();
  const tamanho = numeroDecimal(document.getElementById('pp-pack-size').value);
  const un = document.getElementById('pp-pack-unit').value;
  const essencial = document.getElementById('pp-essencial').checked;
  if (tamanho > 0 && !un) { toast('Escolha a unidade da embalagem (g, kg, ml, L ou un).', 'erro'); return; }
  const existente = nomeGrupo ? estado.grupos.find(x => normBusca(x.nome) === normBusca(nomeGrupo)) : null;
  try {
    if (existente) {
      it.grupo_id = existente.id;
      it.novo_grupo_nome = '';
      if (!!existente.essencial !== essencial) {
        await chamar('SalvarGrupo', { ...existente, essencial });
        estado.grupos = await chamar('ListarGrupos', '');
      }
    } else {
      it.grupo_id = 0;
      it.novo_grupo_nome = nomeGrupo;
      it.novo_essencial = essencial;
    }
  } catch (e) {
    toast(String(e), 'erro', 7000);
    return;
  }
  it.novo_pack_size = tamanho > 0 ? tamanho : 0;
  it.novo_pack_unit = tamanho > 0 ? un : '';
  it.sugestao_ia = false; // o usuário ajustou a proposta
  fecharModal('modal-proposta');
  rerenderLinha(linhaProposta);
}

function adicionarLinha() {
  const itens = estado.compraEditando.itens;
  itens.push(itemVazio());
  document.querySelector('#ed-itens tbody')
    .insertAdjacentHTML('beforeend', linhaItem(itens[itens.length - 1], itens.length - 1));
}

function removerLinha(idx) {
  estado.compraEditando.itens.splice(idx, 1);
  const corpo = document.querySelector('#ed-itens tbody');
  corpo.innerHTML = '';
  estado.compraEditando.itens.forEach((it, i) => corpo.insertAdjacentHTML('beforeend', linhaItem(it, i)));
  atualizarSoma();
}

function atualizarSoma() {
  const c = estado.compraEditando;
  const soma = (c.itens || []).reduce((s, i) => s + (i.total_centavos || 0), 0);
  document.getElementById('ed-soma').textContent = fmtBRL(soma);
  // Nota importada: o total pago é preservado e o excesso dos itens vira desconto.
  // Aviso só quando os itens somam MENOS que o total (item faltante ou parser).
  const desconto = c.origem !== 'manual' && c.total_centavos > 0 ? Math.max(0, soma - c.total_centavos) : 0;
  document.getElementById('ed-total-nota').textContent = c.total_centavos > 0
    ? 'Total da nota (pago): ' + fmtBRL(c.total_centavos) + (desconto > 0 ? ' · Desconto: ' + fmtBRL(desconto) : '')
    : '';
  const aviso = document.getElementById('editor-aviso-soma');
  if (c.total_centavos > 0 && soma < c.total_centavos) {
    aviso.style.display = '';
    aviso.textContent = `A soma dos itens (${fmtBRL(soma)}) é menor que o total da nota (${fmtBRL(c.total_centavos)}). Confira itens faltantes antes de confirmar.`;
  } else {
    aviso.style.display = 'none';
  }
}

async function sugerirAgora() {
  const c = estado.compraEditando;
  if (!c || !c.id) return;
  if (editorSujo() && !await confirmar('Há alterações não salvas no editor; elas serão descartadas. Continuar?')) return;
  carregando(true, 'Pedindo sugestões à IA (só texto)…');
  try {
    const r = await chamar('SugerirAgora', c.id);
    await recarregarBase();
    abrirEditor(r.compra, r.status);
    toast(r.status, 'info', 7000);
  } catch (e) {
    toast(String(e), 'erro', 8000);
  } finally {
    carregando(false);
  }
}

async function reprocessarNota() {
  const c = estado.compraEditando;
  if (!c || !c.id) return;
  if (!await confirmar('Reprocessar substitui os itens pelos do HTML salvo; correções manuais de nome/preço serão perdidas. Continuar?')) return;
  carregando(true, 'Reprocessando o HTML salvo com o parser atual…');
  try {
    const r = await chamar('ReprocessarNota', c.id);
    await recarregarBase();
    abrirEditor(r.compra, r.status);
    toast('Reprocessado! Revise e salve para gravar.', 'info', 7000);
  } catch (e) {
    toast(String(e), 'erro', 8000);
  } finally {
    carregando(false);
  }
}

let salvandoCompra = false;

async function salvarEditando() {
  const c = estado.compraEditando;
  c.mercado_id = parseInt(document.getElementById('ed-mercado').value, 10) || 0;
  c.data = document.getElementById('ed-data').value || agoraLocal();
  c.forma_pagamento = document.getElementById('ed-pagamento').value;
  c.chave_acesso = document.getElementById('ed-chave').value.trim();
  c.observacoes = document.getElementById('ed-obs').value;
  c.itens = (c.itens || []).filter(i => i.nome_bruto && i.nome_bruto.trim());
  if (!c.itens.length) { toast('Adicione pelo menos um item com nome.', 'erro'); return; }
  if (c.itens.some(i => !i.total_centavos && !i.preco_unitario_centavos)) {
    toast('Atenção: há itens sem preço nem total — entraram como R$ 0,00.', 'info', 8000);
  }
  // O total não é sobrescrito aqui: o Go preserva o total pago da nota (ou soma, se manual).
  if (salvandoCompra) return; // duplo clique não confirma/salva duas vezes
  salvandoCompra = true;
  try {
    if (c.novo) {
      await chamar('SalvarCompraManual', c);
      toast('Compra salva.');
    } else {
      await chamar('ConfirmarCompra', c);
      toast('Compra confirmada e aliases aprendidos.');
    }
    await recarregarBase();
    await switchPage('compras');
  } catch (e) {
    toast(String(e), 'erro', 8000);
  } finally {
    salvandoCompra = false;
  }
}

async function excluirEditando() {
  const c = estado.compraEditando;
  if (!c || !c.id) return;
  if (!await confirmar('Excluir esta compra e a foto salva? Não dá para desfazer.')) return;
  try {
    await chamar('ExcluirCompra', c.id);
    await recarregarBase();
    await switchPage('compras');
    toast('Compra excluída.');
  } catch (e) {
    toast(String(e), 'erro');
  }
}