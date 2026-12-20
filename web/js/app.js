(function () {
  'use strict';
  const bp = location.pathname.replace(/\/(?:index\.html)?$/, '').replace(/\/$/, '');
  const api = (chemin, opt) => fetch(bp + chemin, opt).then(async r => {
    const j = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(j.error || r.statusText);
    return j;
  });
  const $ = id => document.getElementById(id);
  const esc = s => String(s).replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
  const tpl = (s, iocs) => String(s).replace(/\{\{([A-Z0-9_]+)\}\}/g, (_, k) => esc(iocs[k] || _));

  let cfg = null, equipe = null, term = null, ws = null, fit = null, hudTimer = null;
  let termResizeObs = null, scenarioTimer = null, derniereReussite = null, fermerTerminal = null;
  const sorties = [];
  const PROMPT_TXT = 'analyste@tcc-ipnet:/evidence$ ';
  const stripAnsi = s => String(s).replace(/\x1b\[[0-9;]*[a-zA-Z]/g, '');

  function ticketHtml(c) {
    const t = c.contenu.ticket;
    return `<div class="tk-head"><span>${t.id}</span><span>${t.priorite}</span></div>
      <h3>${t.titre}</h3><p>${tpl(t.description, cfg.iocs)}</p>
      <p><strong>Mission :</strong> ${t.mission}</p>`;
  }

  function pointsDe(e) {
    let s = 0;
    Object.values(e.etapes || {}).forEach(st => s += st.points || 0);
    return s;
  }

  function fmt(ms) {
    const s = Math.max(0, Math.floor(ms/1000)), m = Math.floor(s/60), r = s%60;
    return String(m).padStart(2,'0')+':'+String(r).padStart(2,'0');
  }

  function majHud() {
    if (!equipe) return;
    $('hud-team').textContent = equipe.nom;
    $('hud-score').textContent = pointsDe(equipe);
    $('hud-res').textContent = equipe.resilience || 0;
    const ecoule = Date.now() - equipe.debutLe;
    $('hud-timer').textContent = fmt(ecoule) + ' / ' + cfg.dureeMinutes + ':00';
  }

  function etapeReglee(id) {
    const st = equipe.etapes[id];
    return st && (st.statut === 'resolue' || st.statut === 'passee');
  }

  function toutesPrecedentesResolues(indexActe, indexEtape) {
    const actes = cfg.contenu.actes;
    for (let a = 0; a < actes.length; a++) {
      for (let s = 0; s < actes[a].etapes.length; s++) {
        if (a === indexActe && s === indexEtape) return true;
        if (!etapeReglee(actes[a].etapes[s].id)) return false;
      }
    }
    return true;
  }

  function afficherActes() {
    const box = $('acts');
    box.innerHTML = '';
    cfg.contenu.actes.forEach((acte, ai) => {
      const entete = document.createElement('div');
      entete.className = 'acte-head';
      entete.innerHTML = `<span class="badge">Acte ${acte.id}</span><h2>${acte.titre}</h2><span class="muted small">${acte.duree}</span>`;
      box.appendChild(entete);
      acte.etapes.forEach((etape, si) => {
        const st = equipe.etapes[etape.id] || { statut:'ouverte', indices:0, erreurs:0, points:0 };
        const accessible = toutesPrecedentesResolues(ai, si);
        const justSolved = st.statut === 'resolue' && etape.id === derniereReussite;
        const el = document.createElement('section');
        el.className = 'card step' + (st.statut==='resolue'?' solved':'') + (justSolved?' just-solved':'') + (accessible && st.statut==='ouverte'?' current':'') + (!accessible?' locked':'');
        el.id = 'step-' + etape.id;
        let badge = st.statut==='resolue' ? `<span class="badge ok">✔ +${st.points} pts</span>` : (!accessible ? `<span class="badge">🔒</span>` : `<span class="badge">${cfg.pointsParEtape} pts</span>`);
        let html = `<div class="card-head"><span class="num">${ai+1}.${si+1}</span><h2>${etape.titre}</h2>${badge}</div>`;
        if (accessible) {
          html += `<p>${tpl(etape.question, cfg.iocs)}</p>`;
          const explication = (equipe.explications && equipe.explications[etape.id]) || etape.explication || '';
          const attaque = (equipe.attaques && equipe.attaques[etape.id]) || etape.attaque;
          const indicesDevoiles = (equipe.indicesDevoiles && equipe.indicesDevoiles[etape.id]) || etape.indices || [];
          const nbIndices = etape.nbIndices ?? (etape.indices || []).length;
          if (etape.auto) {
            html += `<p class="format muted">Validation automatique via le terminal ou les boutons de confinement / Kyverno.</p>`;
            if (justSolved) html += `<div class="status-sign ok" role="status"><span class="sign-icon" aria-hidden="true">✔</span><span>Action validée ! <strong>+${st.points} pts</strong></span></div>`;
            if (st.statut === 'resolue' && explication) html += `<div class="explain"><strong>OK.</strong> ${tpl(explication, cfg.iocs)}</div>`;
          } else if (st.statut !== 'resolue') {
            html += `<p class="format">Format : ${etape.format}</p>
              <form class="row grow answer-form" data-step="${etape.id}">
                <input name="a" type="text" placeholder="${etape.placeholder}" spellcheck="false" autocomplete="off">
                <button class="btn primary" type="submit">Valider</button>
              </form>
              <div class="feedback" id="fb-${etape.id}" role="status" aria-live="polite"></div>`;
            for (let h=0; h<indicesDevoiles.length; h++) html += `<div class="hint-box"><div class="hl">Indice ${h+1}</div>${tpl(indicesDevoiles[h], cfg.iocs)}</div>`;
            if (st.indices < nbIndices)
              html += `<button class="btn hint small" type="button" data-hint="${etape.id}">💡 Indice (−${cfg.coutsIndices[st.indices] ?? 0} pts)</button>`;
          } else {
            if (justSolved) html += `<div class="status-sign ok" role="status"><span class="sign-icon" aria-hidden="true">✔</span><span>Bonne réponse ! <strong>+${st.points} pts</strong></span></div>`;
            if (explication) html += `<div class="explain"><strong>Débrief.</strong> ${tpl(explication, cfg.iocs)}</div>`;
            if (attaque) html += `<div class="tags">${attaque.map(a=>`<span class="tag">${a[0]} · ${a[1]}</span>`).join('')}</div>`;
          }
        }
        el.innerHTML = html;
        box.appendChild(el);
      });
    });
    // fin du parcours ?
    const toutFini = cfg.contenu.actes.every(a => a.etapes.every(s => etapeReglee(s.id)));
    if (toutFini) afficherFin();
    else $('end-card').hidden = true;
  }

  function afficherFin() {
    $('end-card').hidden = false;
    const resume = (equipe && equipe.resumeAttaque) || cfg.contenu.resumeAttaque || [];
    const lignes = resume.map(r =>
      `<tr><td class="mono">${esc(r[0])}</td><td>${esc(r[1])}</td><td>${esc(r[2])}</td><td>${esc(r[3])}</td></tr>`).join('');
    $('end-attack').innerHTML = `<thead><tr><th>ID</th><th>Technique</th><th>Tactique</th><th>Incident</th></tr></thead><tbody>${lignes}</tbody>`;
    $('end-score').innerHTML = [
      [pointsDe(equipe),'Points totaux'],[equipe.resilience||0,'Résilience'],
      [Object.values(equipe.etapes).filter(s=>s.statut==='resolue').length,'Étapes']
    ].map(b=>`<div class="score-box"><div class="v">${b[0]}</div><div class="l">${b[1]}</div></div>`).join('');
  }

  async function rafraichirEquipe() {
    equipe = await api('/api/team?code=' + encodeURIComponent(equipe.code));
    majHud(); afficherActes();
  }

  function brancherLecteur() {
    const dlg = $('term-reader');
    if (!dlg || dlg.dataset.bound) return;
    dlg.dataset.bound = '1';
    const sel = $('reader-select');
    const inp = $('reader-filter');
    const pre = $('reader-pre');
    const cnt = $('reader-count');
    const wrapBtn = $('btn-reader-wrap');
    const copyBtn = $('btn-reader-copy');

    const surlignerHtml = (ligne, motif) => {
      if (!motif) return esc(ligne);
      const min = ligne.toLowerCase();
      const mot = motif.toLowerCase();
      let out = '', pos = 0;
      while (true) {
        const idx = min.indexOf(mot, pos);
        if (idx < 0) {
          out += esc(ligne.slice(pos));
          break;
        }
        out += esc(ligne.slice(pos, idx)) + '<mark>' + esc(ligne.slice(idx, idx + motif.length)) + '</mark>';
        pos = idx + motif.length;
      }
      return out;
    };

    const rendre = () => {
      const idx = Number(sel.value);
      const item = sorties[idx];
      if (!item) {
        pre.textContent = '(aucune sortie enregistrée — exécutez une commande dans la console)';
        cnt.textContent = '';
        return;
      }
      const lignes = item.text.split('\n');
      const motif = inp.value.trim();
      const motMin = motif.toLowerCase();
      const filtrees = motif ? lignes.filter(l => l.toLowerCase().includes(motMin)) : lignes;
      pre.innerHTML = filtrees.length
        ? filtrees.map(l => surlignerHtml(l, motif)).join('\n')
        : '<span class="muted">(aucune ligne correspondante)</span>';
      cnt.textContent = motif
        ? `${filtrees.length} / ${lignes.length} lignes`
        : `${lignes.length} lignes`;
    };

    sel.onchange = rendre;
    inp.oninput = rendre;
    wrapBtn.onclick = () => {
      const on = pre.classList.toggle('wrap');
      wrapBtn.setAttribute('aria-pressed', String(on));
    };
    copyBtn.onclick = async () => {
      const txt = pre.innerText || pre.textContent || '';
      if (!navigator.clipboard) return;
      try {
        await navigator.clipboard.writeText(txt);
        const orig = copyBtn.textContent;
        copyBtn.textContent = 'Copié ✔';
        setTimeout(() => { copyBtn.textContent = orig; }, 1400);
      } catch (_) {}
    };
    dlg.addEventListener('click', (ev) => {
      if (ev.target === dlg) dlg.close();
    });
    dlg._rendre = rendre;
  }

  function connecterTerminal() {
    if (fermerTerminal) { fermerTerminal(); fermerTerminal = null; }
    const el = $('term');
    el.innerHTML = '';
    term = new Terminal({
      cursorBlink: true,
      scrollback: 10000,
      fontSize: 13,
      lineHeight: 1.32,
      fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Consolas, "Liberation Mono", monospace',
      theme: {
        background: '#070c13',
        foreground: '#dbe7f5',
        cursor: '#19e3a1',
        selectionBackground: '#38bdf844',
        cyan: '#38bdf8',
        green: '#19e3a1',
        yellow: '#fbbf24',
        red: '#ff5c6c',
        brightBlack: '#6b829e'
      }
    });
    fit = new FitAddon.FitAddon();
    term.loadAddon(fit);
    term.open(el);
    const ajuster = () => { try { fit && fit.fit(); } catch (_) {} };
    ajuster();

    if (termResizeObs) termResizeObs.disconnect();
    if (typeof ResizeObserver !== 'undefined') {
      termResizeObs = new ResizeObserver(() => requestAnimationFrame(ajuster));
      termResizeObs.observe(el);
    }

    const proto = location.protocol === 'https:' ? 'wss' : 'ws';
    const WS_PING_MS = 25000;
    const WS_PONG_TIMEOUT_MS = 15000;
    const WS_BACKOFF_MAX_MS = 15000;

    let ligne = '';
    let derniereCmd = '';
    let tamponSortie = '';
    const cmdHistory = [];
    let histIdx = 0;

    let pingTimer = null;
    let pongTimer = null;
    let reconnectTimer = null;
    let reconnectAttempts = 0;
    let aDejaConnecte = false;
    let annonceCoupure = false;
    let arretVolontaire = false;
    let sessionInvalide = false;

    const statusEl = $('term-status');
    const statusTxt = $('term-status-txt');
    const btnReconnect = $('btn-term-reconnect');

    const majStatutTerm = (etat, libelle) => {
      if (statusEl) statusEl.dataset.state = etat;
      if (statusTxt) statusTxt.textContent = libelle;
      if (btnReconnect) btnReconnect.hidden = (etat === 'connected' || etat === 'connecting' || sessionInvalide);
    };

    const arreterHeartbeat = () => {
      if (pingTimer) { clearInterval(pingTimer); pingTimer = null; }
      if (pongTimer) { clearTimeout(pongTimer); pongTimer = null; }
    };

    const envoyerPing = () => {
      if (!ws || ws.readyState !== WebSocket.OPEN) return;
      try {
        ws.send('[[PING]]');
      } catch (_) {
        try { ws.close(); } catch (__) {}
        return;
      }
      if (!pongTimer) {
        const cible = ws;
        pongTimer = setTimeout(() => {
          pongTimer = null;
          if (ws === cible && cible.readyState === WebSocket.OPEN) {
            cible.close(4000, 'ping timeout');
          }
        }, WS_PONG_TIMEOUT_MS);
      }
    };

    const demarrerHeartbeat = () => {
      arreterHeartbeat();
      pingTimer = setInterval(envoyerPing, WS_PING_MS);
    };

    const planifierReconnexion = (immediat) => {
      if (arretVolontaire || sessionInvalide) return;
      if (ws && (ws.readyState === WebSocket.OPEN || ws.readyState === WebSocket.CONNECTING)) return;
      if (reconnectTimer) { clearTimeout(reconnectTimer); reconnectTimer = null; }
      const baseDelay = immediat ? 0 : Math.min(WS_BACKOFF_MAX_MS, 1000 * Math.pow(2, Math.min(reconnectAttempts, 4)));
      const delai = immediat ? 0 : Math.round(baseDelay * (0.85 + Math.random() * 0.3));
      if (!immediat) reconnectAttempts++;
      majStatutTerm('reconnecting', 'Reconnexion…');
      reconnectTimer = setTimeout(() => {
        reconnectTimer = null;
        ouvrirSocket(aDejaConnecte);
      }, delai);
    };

    const ouvrirSocket = (estReconnexion) => {
      if (arretVolontaire || sessionInvalide || !equipe) return;
      if (ws && (ws.readyState === WebSocket.OPEN || ws.readyState === WebSocket.CONNECTING)) return;
      if (reconnectTimer) { clearTimeout(reconnectTimer); reconnectTimer = null; }

      majStatutTerm(estReconnexion ? 'reconnecting' : 'connecting', estReconnexion ? 'Reconnexion…' : 'Connexion…');
      const suffixe = estReconnexion ? '&reconnect=1' : '';
      const sock = new WebSocket(`${proto}://${location.host}${bp}/api/ws?code=${encodeURIComponent(equipe.code)}${suffixe}`);
      ws = sock;
      let ouvert = false;

      sock.onopen = () => {
        if (sock !== ws) return;
        ouvert = true;
        reconnectAttempts = 0;
        majStatutTerm('connected', 'Connecté');
        demarrerHeartbeat();
        if (aDejaConnecte && annonceCoupure) {
          term.write('\x1b[32m[reconnecté]\x1b[0m\r\n');
          ligne = '';
          tamponSortie = '';
          derniereCmd = '';
        }
        annonceCoupure = false;
        aDejaConnecte = true;
      };

      sock.onmessage = (ev) => {
        if (sock !== ws) return;
        if (pongTimer) { clearTimeout(pongTimer); pongTimer = null; }
        if (ev.data === '[[PONG]]') return;
        if (ev.data === '[[CLEAR]]') { term.clear(); tamponSortie = ''; return; }
        term.write(ev.data.replace(/\n/g, '\r\n'));

        const propre = stripAnsi(ev.data);
        tamponSortie += propre;
        if (tamponSortie.endsWith(PROMPT_TXT)) {
          const corps = tamponSortie.slice(0, -PROMPT_TXT.length).replace(/^\n+|\n+$/g, '');
          if (derniereCmd && corps) {
            sorties.push({ cmd: derniereCmd, text: corps });
            if (sorties.length > 10) sorties.shift();
          }
          tamponSortie = '';
          derniereCmd = '';
        }

        if (ev.data.includes('✔ action IR validée')) {
          rafraichirEquipe().catch(() => {});
        }
      };

      sock.onerror = () => {};

      sock.onclose = async () => {
        if (sock !== ws) return;
        ws = null;
        arreterHeartbeat();
        if (arretVolontaire) return;

        if (!ouvert && equipe) {
          try {
            const r = await fetch(bp + '/api/team?code=' + encodeURIComponent(equipe.code));
            if (arretVolontaire || ws !== null) return;
            if (r.status === 404) {
              sessionInvalide = true;
              majStatutTerm('disconnected', 'Session expirée');
              term.writeln('\r\n\x1b[31m[session expirée ou réinitialisée — rechargez la page pour rejoindre]\x1b[0m');
              return;
            }
          } catch (_) {
            if (arretVolontaire || ws !== null) return;
          }
        }

        if (!annonceCoupure) {
          annonceCoupure = true;
          term.writeln('\r\n\x1b[33m[connexion interrompue — reconnexion automatique…]\x1b[0m');
        }
        planifierReconnexion(false);
      };
    };

    const surVisibilite = () => {
      if (document.visibilityState !== 'visible' || arretVolontaire || sessionInvalide) return;
      if (ws && ws.readyState === WebSocket.OPEN) {
        envoyerPing();
      } else if (!ws) {
        planifierReconnexion(true);
      }
    };
    const surEnLigne = () => {
      if (arretVolontaire || sessionInvalide) return;
      if (!ws) planifierReconnexion(true);
      else if (ws.readyState === WebSocket.OPEN) envoyerPing();
    };
    document.addEventListener('visibilitychange', surVisibilite);
    window.addEventListener('online', surEnLigne);

    if (btnReconnect) {
      btnReconnect.onclick = () => {
        sessionInvalide = false;
        reconnectAttempts = 0;
        planifierReconnexion(true);
        term.focus();
      };
    }

    const colTerm = document.querySelector('.col-term');
    const btnExpand = $('btn-term-expand');
    const basculerAgrandissement = (forcer) => {
      if (!colTerm || !btnExpand) return;
      const actif = typeof forcer === 'boolean' ? forcer : !colTerm.classList.contains('term-expanded');
      colTerm.classList.toggle('term-expanded', actif);
      document.body.classList.toggle('has-term-expanded', actif);
      btnExpand.textContent = actif ? 'Réduire' : 'Agrandir';
      btnExpand.setAttribute('aria-expanded', String(actif));
      requestAnimationFrame(ajuster);
      term.focus();
    };
    const surKeydown = (ev) => {
      if (ev.key === 'Escape' && colTerm && colTerm.classList.contains('term-expanded') && !document.querySelector('dialog[open]')) {
        basculerAgrandissement(false);
      }
    };

    fermerTerminal = () => {
      arretVolontaire = true;
      arreterHeartbeat();
      if (reconnectTimer) { clearTimeout(reconnectTimer); reconnectTimer = null; }
      document.removeEventListener('visibilitychange', surVisibilite);
      document.removeEventListener('keydown', surKeydown);
      window.removeEventListener('online', surEnLigne);
      window.removeEventListener('resize', ajuster);
      if (termResizeObs) { termResizeObs.disconnect(); termResizeObs = null; }
      if (ws) { try { ws.close(1000, 'quit'); } catch (_) {} ws = null; }
      if (term) { try { term.dispose(); } catch (_) {} term = null; }
    };

    ouvrirSocket(false);

    const remplacerLigne = (nouvelle) => {
      term.write('\b \b'.repeat(ligne.length) + nouvelle);
      ligne = nouvelle;
    };

    const envoyer = (msg) => {
      if (ws && ws.readyState === WebSocket.OPEN) {
        ws.send(msg);
      } else if (!arretVolontaire && !sessionInvalide) {
        planifierReconnexion(true);
      }
    };
    term.onData(donnees => {
      if (donnees === '\x1b[A') {
        if (histIdx > 0) {
          histIdx--;
          remplacerLigne(cmdHistory[histIdx]);
        }
        return;
      }
      if (donnees === '\x1b[B') {
        if (histIdx < cmdHistory.length - 1) {
          histIdx++;
          remplacerLigne(cmdHistory[histIdx]);
        } else {
          histIdx = cmdHistory.length;
          remplacerLigne('');
        }
        return;
      }
      if (donnees.startsWith('\x1b')) return;
      const normalise = donnees.replace(/\r\n/g, '\r');
      for (const ch of normalise) {
        if (ch === '\r' || ch === '\n') {
          term.write('\r\n');
          const cmdTrim = ligne.trim();
          if (cmdTrim && cmdTrim !== 'clear') {
            derniereCmd = cmdTrim;
            tamponSortie = '';
            if (cmdHistory[cmdHistory.length - 1] !== cmdTrim) cmdHistory.push(cmdTrim);
            if (cmdHistory.length > 50) cmdHistory.shift();
          } else {
            derniereCmd = '';
          }
          histIdx = cmdHistory.length;
          envoyer(ligne);
          ligne = '';
        } else if (ch === '\u007f') {
          if (ligne.length) { ligne = ligne.slice(0,-1); term.write('\b \b'); }
        } else if (ch === '\u0003') {
          ligne = ''; derniereCmd = ''; tamponSortie = '';
          term.write('^C\r\n'); envoyer('');
        } else if (ch >= ' ') {
          ligne += ch; term.write(ch);
        }
      }
    });
    window.addEventListener('resize', ajuster);
    $('btn-term-clear').onclick = () => { term.clear(); tamponSortie = ''; envoyer('clear'); term.focus(); };
    if ($('btn-term-smaller')) $('btn-term-smaller').onclick = () => {
      term.options.fontSize = Math.max(11, (term.options.fontSize || 13) - 1);
      ajuster(); term.focus();
    };
    if ($('btn-term-larger')) $('btn-term-larger').onclick = () => {
      term.options.fontSize = Math.min(18, (term.options.fontSize || 13) + 1);
      ajuster(); term.focus();
    };
    if (btnExpand) btnExpand.onclick = () => basculerAgrandissement();
    document.addEventListener('keydown', surKeydown);
    brancherLecteur();
    if ($('btn-term-reader')) $('btn-term-reader').onclick = () => {
      const dlg = $('term-reader');
      const sel = $('reader-select');
      sel.innerHTML = sorties.length
        ? sorties.slice().reverse().map((s, revIdx) => {
            const realIdx = sorties.length - 1 - revIdx;
            return `<option value="${realIdx}">${esc(s.cmd)}</option>`;
          }).join('')
        : '<option value="-1">Aucune sortie</option>';
      sel.value = sorties.length ? String(sorties.length - 1) : '-1';
      if (dlg._rendre) dlg._rendre();
      if (!dlg.open) dlg.showModal();
    };
  }

  async function demarrer() {
    cfg = await api('/api/config');
    document.title = cfg.projet + ' — ' + cfg.titre;
    $('brand-title').textContent = cfg.titre;
    $('start-title').textContent = cfg.titre;
    $('ticket-start').innerHTML = ticketHtml(cfg);
    $('policy-editor').value = cfg.modelePolitique || '';
    brancherAideMemoire();
    brancherScenario();

    const sauvegarde = localStorage.getItem('tcc-ipnet-team');
    if (sauvegarde) {
      try {
        const { code, nom } = JSON.parse(sauvegarde);
        equipe = await api('/api/join', { method:'POST', headers:{'Content-Type':'application/json'}, body: JSON.stringify({ code, nom }) });
        entrer();
        return;
      } catch (_) { localStorage.removeItem('tcc-ipnet-team'); }
    }

    $('join-form').onsubmit = async (e) => {
      e.preventDefault();
      $('join-err').textContent = '';
      try {
        equipe = await api('/api/join', {
          method:'POST', headers:{'Content-Type':'application/json'},
          body: JSON.stringify({ code: $('team-code').value, nom: $('team-name').value })
        });
        localStorage.setItem('tcc-ipnet-team', JSON.stringify({ code: equipe.code, nom: equipe.nom }));
        entrer();
      } catch (err) {
        $('join-err').textContent = err.message;
      }
    };
  }

  function entrer() {
    $('screen-start').hidden = true;
    $('screen-main').hidden = false;
    $('topbar').hidden = false;
    $('ticket-main').innerHTML = ticketHtml(cfg);
    majHud(); afficherActes(); connecterTerminal();
    if (hudTimer) clearInterval(hudTimer);
    hudTimer = setInterval(() => { if (equipe && !equipe.finLe) majHud(); }, 1000);
  }

  function afficherSigne(el, classe, icone, texte) {
    if (!el) return;
    el.className = 'feedback status-sign ' + classe;
    el.innerHTML = `<span class="sign-icon" aria-hidden="true">${icone}</span><span>${esc(texte)}</span>`;
    if (classe === 'bad') {
      el.classList.remove('shake');
      void el.offsetWidth;
      el.classList.add('shake');
    }
  }

  document.addEventListener('input', (e) => {
    const inp = e.target.closest('.answer-form input');
    if (inp) inp.classList.remove('invalid');
  });

  document.addEventListener('submit', async (e) => {
    const f = e.target.closest('.answer-form');
    if (!f) return;
    e.preventDefault();
    const etape = f.dataset.step;
    const input = f.elements.a;
    const btn = f.querySelector('button[type="submit"]');
    const fb = $('fb-' + etape);
    const reponse = input.value.trim();
    if (!reponse) {
      input.classList.add('invalid');
      afficherSigne(fb, 'neutral', '!', 'Saisissez une réponse.');
      input.focus();
      return;
    }
    if (btn) btn.disabled = true;
    try {
      const res = await api('/api/answer', {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ code: equipe.code, etape, reponse })
      });
      equipe = res.equipe;
      majHud();
      if (res.ok) {
        derniereReussite = etape;
        afficherActes();
        const suivant = document.querySelector('.step.current input[name="a"]');
        if (suivant) suivant.focus();
      } else {
        derniereReussite = null;
        input.classList.add('invalid');
        const erreurs = (equipe && equipe.etapes && equipe.etapes[etape] && equipe.etapes[etape].erreurs) || 1;
        afficherSigne(fb, 'bad', '✖', erreurs <= 2
          ? `Incorrect — réessayez (essai ${erreurs}/2 gratuit).`
          : `Incorrect — réessayez (${erreurs} erreurs, −5 pts par erreur supplémentaire).`);
        input.focus();
        input.select();
      }
    } catch (err) {
      afficherSigne(fb, 'bad', '✖', err.message);
    } finally {
      if (btn && btn.isConnected) btn.disabled = false;
    }
  });

  document.addEventListener('click', async (e) => {
    const bh = e.target.closest('[data-hint]');
    if (bh) {
      if (!confirm('Révéler un indice ?')) return;
      equipe = await api('/api/hint', { method:'POST', headers:{'Content-Type':'application/json'}, body: JSON.stringify({ code: equipe.code, etape: bh.dataset.hint }) });
      afficherActes(); majHud();
    }
    const cb = e.target.closest('[data-contain]');
    if (cb) {
      try {
        const res = await api('/api/contain', {
          method:'POST', headers:{'Content-Type':'application/json'},
          body: JSON.stringify({ code: equipe.code, action: cb.dataset.contain })
        });
        equipe = res.equipe;
        $('contain-fb').className = 'feedback ok';
        $('contain-fb').textContent = '✔ Action validée : ' + res.auto;
        majHud(); afficherActes();
      } catch (err) {
        $('contain-fb').className = 'feedback bad';
        $('contain-fb').textContent = '✖ ' + err.message;
      }
    }
  });

  $('btn-policy').onclick = async () => {
    $('policy-fb').className = 'feedback neutral';
    $('policy-fb').textContent = 'Évaluation…';
    try {
      const res = await api('/api/policy', {
        method:'POST', headers:{'Content-Type':'application/json'},
        body: JSON.stringify({ code: equipe.code, yaml: $('policy-editor').value })
      });
      equipe = res.equipe;
      $('policy-fb').className = res.resultat.points > 0 ? 'feedback ok' : 'feedback bad';
      $('policy-fb').textContent = (res.resultat.points > 0 ? '✔ ' : '✖ ') + 'Points de résilience : ' + res.resultat.points + ' / 200';
      $('policy-out').hidden = false;
      $('policy-out').textContent = res.resultat.sortie || JSON.stringify(res.resultat.bloques, null, 2);
      majHud(); afficherActes();
    } catch (err) {
      $('policy-fb').className = 'feedback bad';
      $('policy-fb').textContent = '✖ ' + err.message;
    }
  };

  function etapesScenario() {
    const i = cfg.iocs || {};
    const hote = i.HOTE || 'poste compta';
    const user = i.UTILISATEUR || 'utilisateur';
    return [
      {
        acte: 'Introduction',
        zone: 'Poste comptabilité',
        titre: 'Ouverture de la facture piégée',
        resume: `Sur le poste ${hote} (session ${user}), une pièce jointe bureautique piégée est ouverte. Une macro lance un interpréteur de commandes en arrière-plan.`,
        soc: 'Repérer la chaîne de processus parent → enfant dès l\'accès initial.'
      },
      {
        acte: 'Acte 1 — Mémoire',
        zone: 'Mémoire vive (Volatility)',
        titre: 'Script masqué et dépôt de charge utile',
        resume: 'Un script encodé s\'exécute sans fenêtre visible, télécharge un exécutable dans le profil utilisateur et laisse ses traces en mémoire vive.',
        soc: 'Volatility 3 (pstree, cmdline) révèle le script encodé même effacé du disque.'
      },
      {
        acte: 'Acte 1 — Mémoire',
        zone: 'Pare-feu NDR ↔ C2',
        titre: 'Canal sortant persistant vers un C2',
        resume: 'La charge utile établit une connexion TCP sortante inhabituelle vers un serveur externe. Le pare-feu NDR remonte l\'alerte qui ouvre le ticket.',
        soc: 'Corréler les connexions actives (netscan) avec les processus suspects en RAM.'
      },
      {
        acte: 'Acte 1 → 2 — Pivot',
        zone: 'Poste → API Kubernetes',
        titre: 'Vol d\'identifiants Kubernetes en RAM',
        resume: 'Un outil d\'administration cloud resté ouvert sur le poste expose un fragment de configuration et un jeton de compte de service sur-privilégié.',
        soc: 'Inspecter les variables d\'environnement (envars) et les artefacts mémoire.'
      },
      {
        acte: 'Acte 2 — Pivot Cloud',
        zone: 'Cluster Kubernetes',
        titre: 'Conteneur privilégié, montage hôte et exfiltration',
        resume: 'Avec le jeton dérobé, l\'attaquant crée un pod privilégié montant la racine du nœud, lit un secret applicatif et déclenche les sondes runtime (Falco & Audit).',
        soc: 'Croiser le journal d\'audit Kubernetes, les alertes Falco et l\'inspection kubectl.'
      },
      {
        acte: 'Acte 3 — Réponse → Résilience',
        zone: 'Contrôle d\'admission',
        titre: 'Confinement et blocage à l\'admission',
        resume: 'Le pod illégitime est supprimé, le jeton révoqué, l\'egress isolé par NetworkPolicy et une politique Kyverno bloque toute tentative rejouée.',
        soc: 'Passer de la détection après coup (runtime) à la prévention systématique (admission).'
      }
    ];
  }

  function htmlScenario() {
    const i = cfg.iocs || {};
    const ticket = (cfg.contenu && cfg.contenu.ticket) || {};
    const ent = esc(i.ENTREPRISE || 'Nordik Logistics');
    const hote = esc(i.HOTE || 'le poste');
    const user = esc(i.UTILISATEUR || 'comptabilité');
    const etapes = etapesScenario();
    const budget = [
      ['Intro', 3, 'Ticket et console'],
      ['Acte 1', 12, 'Mémoire du poste'],
      ['Acte 2', 10, 'Pivot cloud'],
      ['Acte 3', 12, 'Confinement et Kyverno'],
      ['Finale', 3, 'Débrief']
    ];
    const maxMin = 12;

    const svg = `
    <svg class="scene-svg" viewBox="0 0 960 430" role="img" aria-label="Architecture animée de l'incident en six étapes, du poste comptabilité au cluster Kubernetes et au blocage Kyverno">
      <defs>
        <marker id="arr-cyan" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse">
          <path d="M 0 1.5 L 8 5 L 0 8.5 z" fill="#38bdf8" />
        </marker>
        <marker id="arr-red" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse">
          <path d="M 0 1.5 L 8 5 L 0 8.5 z" fill="#ff5c6c" />
        </marker>
        <marker id="arr-amber" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse">
          <path d="M 0 1.5 L 8 5 L 0 8.5 z" fill="#fbbf24" />
        </marker>
        <marker id="arr-green" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse">
          <path d="M 0 1.5 L 8 5 L 0 8.5 z" fill="#19e3a1" />
        </marker>
        <marker id="arr-muted" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse">
          <path d="M 0 1.5 L 8 5 L 0 8.5 z" fill="#46607d" />
        </marker>
      </defs>

      <!-- Trois zones architecturales -->
      <g class="zone zone-host">
        <rect class="zone-box" x="16" y="16" width="278" height="398" rx="14" />
        <text class="zone-title" x="32" y="38">POSTE COMPTA · ${hote}</text>
        <text class="zone-sub" x="32" y="54">Windows · Capture RAM</text>
      </g>
      <g class="zone zone-net">
        <rect class="zone-box" x="341" y="16" width="278" height="398" rx="14" />
        <text class="zone-title" x="357" y="38">RÉSEAU &amp; PASSERELLE</text>
        <text class="zone-sub" x="357" y="54">Pare-feu NDR · C2 · Pivot</text>
      </g>
      <g class="zone zone-k8s">
        <rect class="zone-box" x="666" y="16" width="278" height="398" rx="14" />
        <text class="zone-title" x="682" y="38">CLUSTER KUBERNETES</text>
        <text class="zone-sub" x="682" y="54">Namespace métier · Cloud</text>
      </g>

      <!-- Flux inter-zones (base + couche animée par étape) -->
      <!-- Etape 0 : Facture -> Arbre de processus -->
      <g class="flow flow-s0">
        <path class="flow-trail" d="M 155 132 L 155 158" marker-end="url(#arr-muted)" />
        <path class="flow-pulse flow-amber" d="M 155 132 L 155 158" marker-end="url(#arr-amber)" />
      </g>

      <!-- Etape 1 : Escalade interne / RAM Volatility -->
      <g class="flow flow-s1">
        <path class="flow-trail" d="M 278 190 C 310 190, 310 236, 278 236" marker-end="url(#arr-muted)" />
        <path class="flow-pulse flow-cyan" d="M 278 190 C 310 190, 310 236, 278 236" marker-end="url(#arr-cyan)" />
      </g>

      <!-- Etape 2 : Connexion sortante via NDR -> C2 et retour charge utile -->
      <g class="flow flow-s2">
        <path class="flow-trail" d="M 278 202 C 320 202, 326 212, 357 212" marker-end="url(#arr-muted)" />
        <path class="flow-trail" d="M 480 174 L 480 144" marker-end="url(#arr-muted)" />
        <path class="flow-trail" d="M 357 104 C 314 104, 318 180, 278 180" marker-end="url(#arr-muted)" />
        <path class="flow-pulse flow-red" d="M 278 202 C 320 202, 326 212, 357 212" marker-end="url(#arr-red)" />
        <path class="flow-pulse flow-red" d="M 480 174 L 480 144" marker-end="url(#arr-red)" />
        <path class="flow-pulse flow-amber" d="M 357 104 C 314 104, 318 180, 278 180" marker-end="url(#arr-amber)" />
      </g>

      <!-- Etape 3 : RAM expose le jeton -> Canal API -->
      <g class="flow flow-s3">
        <path class="flow-trail" d="M 155 266 L 155 294" marker-end="url(#arr-muted)" />
        <path class="flow-trail" d="M 278 345 L 357 345" marker-end="url(#arr-muted)" />
        <path class="flow-pulse flow-cyan" d="M 155 266 L 155 294" marker-end="url(#arr-cyan)" />
        <path class="flow-pulse flow-cyan" d="M 278 345 L 357 345" marker-end="url(#arr-cyan)" />
      </g>

      <!-- Etape 4 : Pivot API -> Pod malveillant -> Secret -> Exfiltration -->
      <g class="flow flow-s4">
        <path class="flow-trail" d="M 603 336 C 642 336, 640 250, 682 250" marker-end="url(#arr-muted)" />
        <path class="flow-trail" d="M 805 302 L 805 316" marker-end="url(#arr-muted)" />
        <path class="flow-trail" d="M 682 362 C 638 362, 642 122, 603 122" marker-end="url(#arr-muted)" />
        <path class="flow-pulse flow-red" d="M 603 336 C 642 336, 640 250, 682 250" marker-end="url(#arr-red)" />
        <path class="flow-pulse flow-red" d="M 805 302 L 805 316" marker-end="url(#arr-red)" />
        <path class="flow-pulse flow-red" d="M 682 362 C 638 362, 642 122, 603 122" marker-end="url(#arr-red)" />
      </g>

      <!-- Etape 5 : Rejeu attaque bloqué sur le bouclier Kyverno -->
      <g class="flow flow-s5">
        <path class="flow-pulse flow-green" d="M 603 318 C 644 318, 638 98, 678 98" />
        <path class="flow-bounce" d="M 678 98 C 654 98, 644 76, 630 60" marker-end="url(#arr-red)" />
        <g class="blocked-tag">
          <rect x="606" y="36" width="66" height="20" rx="6" />
          <text x="639" y="49" text-anchor="middle">BLOQUÉ</text>
        </g>
      </g>

      <!-- Noeuds Zone 1 -->
      <g class="node node-phish">
        <rect class="node-box" x="32" y="68" width="246" height="64" rx="10" />
        <rect class="pill-box pill-amber" x="44" y="80" width="44" height="18" rx="5" />
        <text class="pill-txt pill-amber" x="66" y="92" text-anchor="middle">DOCM</text>
        <text class="node-title" x="96" y="93">Facture piégée</text>
        <text class="node-sub" x="44" y="116">Ouverture (${user}) · macro simulée</text>
      </g>

      <g class="node node-ram">
        <rect class="node-box" x="32" y="158" width="246" height="108" rx="10" />
        <rect class="pill-box pill-cyan" x="44" y="170" width="38" height="18" rx="5" />
        <text class="pill-txt pill-cyan" x="63" y="182" text-anchor="middle">RAM</text>
        <text class="node-title" x="90" y="183">Processus &amp; script</text>
        <text class="node-sub" x="44" y="204">Interpréteur caché → charge utile</text>
        <text class="node-sub" x="44" y="221">Dump mémoire capturé</text>
        <rect class="vol-chip" x="44" y="233" width="222" height="22" rx="5" />
        <text class="vol-chip-txt" x="155" y="248" text-anchor="middle">Volatility 3 · pstree / cmdline</text>
      </g>

      <g class="node node-token">
        <rect class="node-box" x="32" y="294" width="246" height="102" rx="10" />
        <rect class="pill-box pill-cyan" x="44" y="306" width="48" height="18" rx="5" />
        <text class="pill-txt pill-cyan" x="68" y="318" text-anchor="middle">TOKEN</text>
        <text class="node-title" x="100" y="319">Jeton cloud en RAM</text>
        <text class="node-sub" x="44" y="340">Client kube actif + config</text>
        <text class="node-sub" x="44" y="357">Compte de service exposé</text>
        <g class="stamp-revoked">
          <rect x="190" y="366" width="76" height="20" rx="5" />
          <text x="228" y="379" text-anchor="middle">RÉVOQUÉ</text>
        </g>
      </g>

      <!-- Noeuds Zone 2 -->
      <g class="node node-c2">
        <rect class="node-box" x="357" y="68" width="246" height="76" rx="10" />
        <rect class="pill-box pill-red" x="369" y="80" width="34" height="18" rx="5" />
        <text class="pill-txt pill-red" x="386" y="92" text-anchor="middle">C2</text>
        <text class="node-title" x="411" y="93">Serveur externe (C2)</text>
        <text class="node-sub" x="369" y="114">Distribution binaire &amp; canal TCP</text>
        <text class="node-sub" x="369" y="131">Collecte d'exfiltration</text>
      </g>

      <g class="node node-ndr">
        <circle class="ndr-ring" cx="480" cy="211" r="34" />
        <rect class="node-box" x="357" y="174" width="246" height="74" rx="10" />
        <rect class="pill-box pill-amber" x="369" y="186" width="38" height="18" rx="5" />
        <text class="pill-txt pill-amber" x="388" y="198" text-anchor="middle">NDR</text>
        <text class="node-title" x="415" y="199">Pare-feu réseau</text>
        <text class="node-sub" x="369" y="222">Flux sortant anormal détecté</text>
      </g>

      <g class="node node-pivot">
        <rect class="node-box" x="357" y="294" width="246" height="102" rx="10" />
        <rect class="pill-box pill-cyan" x="369" y="306" width="46" height="18" rx="5" />
        <text class="pill-txt pill-cyan" x="392" y="318" text-anchor="middle">PIVOT</text>
        <text class="node-title" x="423" y="319">API Cloud distante</text>
        <text class="node-sub" x="369" y="340">Rebond du poste vers le cluster</text>
        <text class="node-sub" x="369" y="357">Journal d'audit Kubernetes activé</text>
      </g>

      <!-- Noeuds Zone 3 -->
      <g class="node node-kyverno">
        <rect class="node-box shield-box" x="682" y="68" width="246" height="60" rx="10" />
        <rect class="pill-box pill-green" x="694" y="79" width="60" height="18" rx="5" />
        <text class="pill-txt pill-green" x="724" y="91" text-anchor="middle">KYVERNO</text>
        <text class="node-title" x="762" y="92">Admission Enforce</text>
        <text class="node-sub" x="694" y="114">Privilèges · hostPath · registres</text>
      </g>

      <g class="node node-goodpod">
        <rect class="node-box" x="682" y="140" width="246" height="54" rx="10" />
        <rect class="pill-box pill-green" x="694" y="150" width="32" height="17" rx="5" />
        <text class="pill-txt pill-green" x="710" y="162" text-anchor="middle">OK</text>
        <text class="node-title" x="734" y="162">Pod métier légitime</text>
        <text class="node-sub" x="694" y="181">Registre approuvé · isolé</text>
      </g>

      <g class="node node-malpod">
        <rect class="netpol-cage" x="676" y="202" width="258" height="106" rx="13" />
        <rect class="node-box" x="682" y="208" width="246" height="94" rx="10" />
        <rect class="pill-box pill-red" x="694" y="219" width="46" height="18" rx="5" />
        <text class="pill-txt pill-red" x="717" y="231" text-anchor="middle">FALCO</text>
        <text class="node-title" x="748" y="232">Workload illégitime</text>
        <text class="node-sub" x="694" y="253">Privilégié · montage hôte /</text>
        <text class="node-sub" x="694" y="270">Image hors registre approuvé</text>
        <g class="stamp-contained">
          <rect x="832" y="274" width="84" height="20" rx="5" />
          <text x="874" y="287" text-anchor="middle">CONFINÉ</text>
        </g>
      </g>

      <g class="node node-secret">
        <rect class="node-box" x="682" y="316" width="246" height="80" rx="10" />
        <rect class="pill-box pill-amber" x="694" y="328" width="54" height="18" rx="5" />
        <text class="pill-txt pill-amber" x="721" y="340" text-anchor="middle">SECRET</text>
        <text class="node-title" x="756" y="341">Secret applicatif</text>
        <text class="node-sub" x="694" y="362">Lu via le pod compromis</text>
        <text class="node-sub" x="694" y="379">Protégé après confinement</text>
      </g>
    </svg>`;

    const liste = etapes.map((et, n) =>
      `<li data-step-idx="${n}" tabindex="0" role="button" aria-label="Étape ${n + 1} : ${esc(et.titre)}">` +
      `<span class="chain-k">${n + 1}</span>` +
      `<div><span class="chain-act">${esc(et.acte)}</span><strong>${esc(et.titre)}</strong><p>${esc(et.resume)}</p></div>` +
      `</li>`).join('');

    const barres = budget.map((b, n) => {
      const pct = Math.round(b[1] / maxMin * 100);
      return '<div class="budget-row" style="--i:' + n + '"><span class="budget-name">' + esc(b[0]) + '</span>' +
        '<span class="track" title="' + b[1] + ' min"><span class="fill" style="--w:' + pct + '%"></span></span>' +
        '<span class="mono budget-min">' + b[1] + ' min</span><span class="muted small">' + esc(b[2]) + '</span></div>';
    }).join('');

    return '<p class="scenario-lead">Chez <strong>' + ent + '</strong>, le poste <code>' + hote + '</code> ' +
      '(compte <code>' + user + '</code>) a ouvert une facture. Le ticket <code>' + esc(ticket.id || 'INC-2026-1042') + '</code> ' +
      'demande de reconstituer l\'attaque en mémoire, de suivre le pivot vers Kubernetes, puis de contenir et durcir.</p>' +
      '<p class="muted small">Ce briefing animé illustre l\'architecture complète de l\'incident sans dévoiler les indicateurs : ceux-ci restent à extraire dans la console.</p>' +
      '<div class="scenario-theater" id="scenario-theater" data-stage="0">' +
      '  <div class="theater-bar">' +
      '    <div class="theater-status">' +
      '      <span class="badge ok mono" id="theater-step-pill">Étape 1 / 6</span>' +
      '      <span class="badge" id="theater-act-pill">Introduction</span>' +
      '      <span class="muted small" id="theater-zone-pill">Poste comptabilité</span>' +
      '    </div>' +
      '    <div class="theater-controls">' +
      '      <button class="btn ghost small" id="btn-scene-prev" type="button" aria-label="Étape précédente">◀ Précédent</button>' +
      '      <button class="btn small" id="btn-scene-play" type="button" aria-pressed="true">❚❚ Pause</button>' +
      '      <button class="btn ghost small" id="btn-scene-next" type="button" aria-label="Étape suivante">Suivant ▶</button>' +
      '      <button class="btn ghost small" id="btn-scene-replay" type="button" aria-label="Rejouer depuis le début">↻ Rejouer</button>' +
      '    </div>' +
      '  </div>' +
      svg +
      '  <div class="theater-narrative" id="scenario-narrative" aria-live="polite"></div>' +
      '</div>' +
      '<ol class="chain" id="scenario-cards">' + liste + '</ol>' +
      '<div class="ia-callout">' +
      '  <strong>Fil conducteur — IA en cybersécurité :</strong>' +
      '  <span>Côté attaquant, l\'IA facilite des leurres crédibles et des scripts obfusqués ; côté Blue Team, elle accélère le tri des journaux (<code>jq</code>, corrélation), toujours sous <strong>vérification humaine</strong> dans les preuves.</span>' +
      '</div>' +
      '<h3>Budget de 40 minutes</h3>' +
      '<div class="budget" role="img" aria-label="Intro 3 minutes, acte 1 12 minutes, acte 2 10 minutes, acte 3 12 minutes, finale 3 minutes">' +
      barres + '</div>';
  }

  function brancherScenario() {
    const boite = $('scenario');
    if (!boite) return;
    const arreterLecture = () => {
      if (scenarioTimer) { clearInterval(scenarioTimer); scenarioTimer = null; }
    };
    const ouvrir = () => {
      arreterLecture();
      $('scenario-body').innerHTML = htmlScenario();
      const etapes = etapesScenario();
      const theater = $('scenario-theater');
      const cards = Array.from(document.querySelectorAll('#scenario-cards li'));
      const btnPlay = $('btn-scene-play');
      const reduceMotion = window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches;
      let idx = 0;
      let lecture = !reduceMotion;

      const afficherEtape = (n) => {
        idx = ((n % etapes.length) + etapes.length) % etapes.length;
        const et = etapes[idx];
        theater.dataset.stage = String(idx);
        $('theater-step-pill').textContent = `Étape ${idx + 1} / ${etapes.length}`;
        $('theater-act-pill').textContent = et.acte;
        $('theater-zone-pill').textContent = et.zone;
        $('scenario-narrative').innerHTML =
          `<div class="nar-title"><strong>${idx + 1}. ${esc(et.titre)}</strong></div>` +
          `<p>${esc(et.resume)}</p>` +
          `<p class="nar-soc"><span class="badge ok">Blue Team</span> ${esc(et.soc)}</p>`;
        cards.forEach((c, ci) => {
          c.classList.toggle('is-active', ci === idx);
          c.classList.toggle('is-past', ci < idx);
        });
      };

      const majBoutonLecture = () => {
        btnPlay.textContent = lecture ? '❚❚ Pause' : '▶ Lecture';
        btnPlay.setAttribute('aria-pressed', String(lecture));
        theater.classList.toggle('is-playing', lecture);
      };

      const demarrerLecture = () => {
        arreterLecture();
        if (!lecture) return;
        scenarioTimer = setInterval(() => {
          afficherEtape(idx + 1);
        }, 3800);
      };

      $('btn-scene-prev').onclick = () => {
        lecture = false; majBoutonLecture(); arreterLecture();
        afficherEtape(idx - 1);
      };
      $('btn-scene-next').onclick = () => {
        lecture = false; majBoutonLecture(); arreterLecture();
        afficherEtape(idx + 1);
      };
      btnPlay.onclick = () => {
        lecture = !lecture;
        majBoutonLecture();
        if (lecture) demarrerLecture();
        else arreterLecture();
      };
      $('btn-scene-replay').onclick = () => {
        afficherEtape(0);
        lecture = !reduceMotion;
        majBoutonLecture();
        if (lecture) demarrerLecture();
      };
      cards.forEach((c, ci) => {
        const choisir = () => {
          lecture = false; majBoutonLecture(); arreterLecture();
          afficherEtape(ci);
        };
        c.onclick = choisir;
        c.onkeydown = (ev) => {
          if (ev.key === 'Enter' || ev.key === ' ') { ev.preventDefault(); choisir(); }
        };
      });

      afficherEtape(0);
      majBoutonLecture();
      if (lecture) demarrerLecture();
      if (!boite.open) boite.showModal();
    };
    boite.addEventListener('close', arreterLecture);
    boite.addEventListener('click', (ev) => { if (ev.target === boite) boite.close(); });
    if ($('btn-scenario')) $('btn-scenario').onclick = ouvrir;
    if ($('btn-scenario-start')) $('btn-scenario-start').onclick = ouvrir;
  }

  function brancherAideMemoire() {
    if (!$('btn-cheat') || !cfg.contenu.aideMemoire) return;
    $('cheat-table').innerHTML = cfg.contenu.aideMemoire.map(r =>
      '<tr><td><code>'+r[0].replace(/</g,'&lt;')+'</code></td><td>'+r[1]+'</td></tr>').join('');
    $('btn-cheat').onclick = () => $('cheat').showModal();
  }

  $('btn-reset').onclick = () => {
    if (fermerTerminal) { fermerTerminal(); fermerTerminal = null; }
    localStorage.removeItem('tcc-ipnet-team');
    location.href = bp + '/';
  };

  demarrer().catch(err => { document.body.innerHTML = '<p style="color:#ff5c6c;padding:2rem">Erreur de configuration : '+esc(err.message)+'</p>'; });
})();
