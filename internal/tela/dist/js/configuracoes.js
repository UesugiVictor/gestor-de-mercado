// configuracoes.js — provedor de IA, chave, modelo e teste de conexão.

async function carregarConfig() {
  const c = await chamar('ObterConfig');
  document.getElementById('cfg-provedor').value = c.provedor || 'gemini';
  document.getElementById('cfg-modelo').value = c.modelo || '';
  document.getElementById('cfg-chave').value = c.chave_api || '';
  document.getElementById('cfg-base').value = c.base_url || '';
  document.getElementById('cfg-orcamento').value = c.orcamento_mensal_usd || 2;
  document.getElementById('cfg-cotacao').value = c.cotacao_dolar_brl || 5.5;
  document.getElementById('cfg-ia-desligada').checked = !!c.ia_desligada;
  alternarProvedor();
  const u = await chamar('ObterUsoIA');
  const cot = c.cotacao_dolar_brl || 5.5;
  const custo = u.custo_micro_usd / 1e6, orc = u.orcamento_micro_usd / 1e6;
  document.getElementById('cfg-uso-ia').textContent =
    `${fmtMes(u.mes)}: ${u.chamadas} chamada(s) · ${(u.tokens_entrada + u.tokens_saida).toLocaleString('pt-BR')} tokens · ` +
    `custo estimado US$ ${custo.toFixed(2)} (≈ R$ ${(custo * cot).toFixed(2)}) de US$ ${orc.toFixed(2)} (≈ R$ ${(orc * cot).toFixed(2)})` +
    (u.desligada ? ' · IA DESLIGADA' : '');
  document.getElementById('cfg-uso-barra').style.width = (orc > 0 ? Math.min(100, custo / orc * 100) : 0) + '%';
  document.getElementById('cfg-uso-erro').textContent = u.ultimo_erro
    ? `Última tentativa (${u.quando}): ${u.ultimo_status} — ${u.ultimo_erro}`
    : (u.ultimo_status ? `Última tentativa: ${u.ultimo_status}` : '');
  document.getElementById('cfg-sobre').textContent =
    'Gestor de Mercado v' + await chamar('Versao') +
    ' — dados e fotos ficam só neste computador (Application Support/GestorDeMercado). ' +
    'A foto da nota nunca é enviada à IA: a leitura é QR local + SEFAZ; a IA só classifica nomes.';
  await carregarCaptura();
}

// ---- Captura rápida no navegador ----
async function carregarCaptura() {
  const info = await chamar('ObterInfoCaptura');
  estado.infoCaptura = info;
  document.getElementById('cfg-captura-status').textContent = info.ativo
    ? `Ativo em 127.0.0.1:${info.porta} — só este computador consegue enviar.`
    : `Inativo: não consegui abrir a porta ${info.porta} (ocupada?). Feche o app que usa essa porta e reabra o Gestor.`;
  document.getElementById('cfg-bookmarklet').href = info.bookmarklet;
}

async function copiarBookmarklet() {
  const info = estado.infoCaptura || await chamar('ObterInfoCaptura');
  try {
    await navigator.clipboard.writeText(info.bookmarklet);
    toast('Código copiado. Cole na URL de um favorito novo, ou arraste o botão azul para a barra de favoritos.', 'info', 8000);
  } catch (e) {
    toast('Não consegui copiar automaticamente — arraste o botão azul para a barra de favoritos.', 'erro', 8000);
  }
}

async function gerarNovoToken() {
  if (!await confirmar('Gerar um novo token invalida o favorito antigo no navegador — você precisará arrastar o botão de novo. Continuar?')) return;
  try {
    await chamar('RegenerarTokenCaptura');
    await carregarCaptura();
    toast('Novo token gerado. Arraste o botão azul para a barra de favoritos de novo.', 'info', 8000);
  } catch (e) {
    toast(String(e), 'erro', 8000);
  }
}

function alternarProvedor() {
  const provedor = document.getElementById('cfg-provedor').value;
  const base = document.getElementById('cfg-base-label');
  const dica = document.getElementById('cfg-dica');
  const modelo = document.getElementById('cfg-modelo');
  if (provedor === 'gemini') {
    base.style.display = 'none';
    modelo.placeholder = 'gemini-flash-latest';
    dica.textContent = 'Crie uma chave gratuita em aistudio.google.com. Com créditos/tier pago, ' +
      'o Google não usa seus dados para treinamento; o free tier usa e tem limite diário. ' +
      'Aqui o Gemini só classifica nomes (texto) — nunca lê fotos.';
  } else {
    base.style.display = '';
    modelo.placeholder = 'deepseek-flash';
    dica.textContent = 'Para classificação: DeepSeek (https://api.deepseek.com), Qwen (DashScope ' +
      'compatible-mode), OpenAI e outros endpoints compatíveis. Só texto, sem imagens.';
  }
}

async function testarConexao() {
  carregando(true, 'Testando a chave…');
  try {
    await salvarConfig(true);
    await chamar('TestarConexao');
    toast('Conexão OK! A chave é válida.');
  } catch (e) {
    toast(String(e), 'erro', 8000);
  } finally {
    carregando(false);
  }
}

async function salvarConfig(silencioso) {
  const c = {
    provedor: document.getElementById('cfg-provedor').value,
    modelo: document.getElementById('cfg-modelo').value.trim(),
    chave_api: document.getElementById('cfg-chave').value.trim(),
    base_url: document.getElementById('cfg-base').value.trim(),
    orcamento_mensal_usd: parseFloat(document.getElementById('cfg-orcamento').value) || 2,
    cotacao_dolar_brl: parseFloat(document.getElementById('cfg-cotacao').value) || 5.5,
    ia_desligada: document.getElementById('cfg-ia-desligada').checked,
  };
  if (silencioso) { await chamar('SalvarConfig', c); return; } // quem chamou trata o erro
  try {
    await chamar('SalvarConfig', c);
    toast('Configuração salva.');
    await carregarConfig();
  } catch (e) {
    // Ex.: orçamento/cotação fora dos limites — o Go recusa e explica.
    toast(String(e), 'erro', 8000);
  }
}

async function exportarBanco() {
  try {
    const caminho = await chamar('ExportarBanco');
    if (caminho) toast('Cópia exportada: ' + caminho, 'ok', 9000);
  } catch (e) {
    toast(String(e), 'erro', 8000);
  }
}