import { $, files, h, size } from './dom.js';
import { History } from './chart.js';

const api = window.go.main.App;
const STATES = {
  on: ['Active', 'good'], off: ['Off', ''], failed: ['Failed', 'bad'], stopped: ['Stopped', 'bad'], missing: ['Not installed', ''],
};
const PAGE = 300; // Rows of the capture list added at a time

const form = $('#form');
const history = new History($('#tooltip'));
let state = null;   // Last reading
let session = 0;    // Changes on every connection, to ignore late answers
let interval = 5;
let language = 'en'; // Of the instructions
let timer, pending, busy = false;

// ---------------------------------------------------------------- messages

let messageTimer;
function say(text, wait = 5000) {
  clearTimeout(messageTimer);
  const box = $('#message');
  // Inside the open dialog, because a dialog covers everything else
  ($('dialog[open]') ?? document.body).append(box);
  box.textContent = text;
  if (wait) messageTimer = setTimeout(() => { box.textContent = ''; }, wait);
}

function ask(question, action) {
  const dialog = $('#ask');
  $('p', dialog).textContent = question;
  $('.primary', dialog).textContent = action;
  dialog.returnValue = '';
  dialog.showModal();
  $('.primary', dialog).focus();
  return new Promise((resolve) => dialog.addEventListener('close', () => resolve(dialog.returnValue === 'yes'), { once: true }));
}

function sheet(title, ...content) {
  const dialog = $('#sheet');
  $('h2', dialog).textContent = title;
  $('.body', dialog).replaceChildren(...content);
  if (!dialog.open) dialog.showModal();
  $('.body', dialog).scrollTop = 0;
  $('.body', dialog).focus();
}

for (const dialog of document.querySelectorAll('dialog')) {
  dialog.addEventListener('click', (event) => {
    const button = event.target.closest('button[value]');
    if (button) dialog.close(button.value);
  });
  dialog.addEventListener('close', () => document.body.append($('#message')));
}

// ---------------------------------------------------------------- login

function showLogin(error = '') {
  session++;
  clearTimeout(timer);
  history.clear();
  state = null;
  document.querySelectorAll('dialog[open]').forEach((dialog) => dialog.close());
  $('#interfaces').replaceChildren();
  $('#meta').textContent = '';
  for (const id of ['#dashboard', '#tools', '#summary', '#lost']) $(id).hidden = true;
  $('#login').hidden = false;
  $('#login-error').textContent = error;
}

function showAuth() {
  const auth = form.auth.value;
  for (const field of form.querySelectorAll('[data-auth]')) field.hidden = !field.dataset.auth.split(' ').includes(auth);
  $('#secret-label').textContent = auth === 'key' ? 'Passphrase of the key, if it has one' : 'Password';
  $('#sudo-help').textContent = auth === 'password' ? 'Leave it empty if it is the same password.' : 'Leave it empty if sudo does not ask for one, or for root.';
}

async function connect(trust = '') {
  const login = {
    host: form.host.value, user: form.user.value, port: Number(form.port.value) || 0, auth: form.auth.value,
    keyFile: form.keyFile.value, secret: form.secret.value, sudoPassword: form.sudoPassword.value,
  };
  const button = $('#connect');
  button.disabled = true;
  button.textContent = 'Connecting…';
  $('#login-error').textContent = '';
  let attempt;
  try {
    attempt = await api.Connect(login, trust);
  } catch (error) {
    attempt = { error: String(error) };
  }
  button.disabled = false;
  button.textContent = 'Connect';

  if (attempt.hostKey) {
    const { host, type, fingerprint } = attempt.hostKey;
    const yes = await ask(`First connection to ${host}.\n\nIts ${type} key is\n${fingerprint}\n\n`
      + 'To be sure that it is your server, compare it with this, run there:\n'
      + 'for k in /etc/ssh/ssh_host_*.pub; do ssh-keygen -lf $k; done', 'Trust and connect');
    if (yes) await connect(fingerprint);
    return;
  }
  if (!attempt.connected) {
    $('#login-error').textContent = attempt.error;
    (attempt.needSudo ? form.sudoPassword : form.secret).select(); // To write it again
    return;
  }
  form.secret.value = form.sudoPassword.value = '';
  session++;
  $('#login').hidden = true;
  $('#dashboard').hidden = $('#tools').hidden = false;
  await refresh();
  timer = later(1); // Second sample soon, to show real rates
}

form.addEventListener('submit', (event) => { event.preventDefault(); connect(); });
form.addEventListener('change', showAuth);
$('#choose').addEventListener('click', async () => {
  const file = await api.ChooseKey();
  if (file) form.keyFile.value = file;
});
$('#disconnect').addEventListener('click', () => { showLogin(); api.Disconnect(); });

// ---------------------------------------------------------------- dashboard

const later = (seconds) => { clearTimeout(timer); return setTimeout(refresh, seconds * 1000); };

function refresh() {
  pending ??= read().finally(() => { pending = null; });
  return pending;
}

async function read() {
  const mine = session;
  let reading;
  try {
    reading = await api.Status();
  } catch (error) {
    reading = { error: String(error), retry: true };
  }
  if (mine !== session) return;
  if (reading.error && !reading.retry) {
    showLogin(reading.error);
    api.Disconnect(); // Forget the passwords
    return;
  }
  const again = !$('#lost').hidden; // It was already lost before this reading
  $('#dashboard').classList.toggle('stale', Boolean(reading.error));
  $('#lost').hidden = !reading.error;
  if (reading.error) {
    status($('#summary'), 'No connection', 'bad').hidden = false;
    $('#lost').textContent = `${reading.error[0].toUpperCase()}${reading.error.slice(1)}. Trying again…`;
  } else {
    state = reading.state;
    history.add(state);
    render();
  }
  timer = later(!reading.error ? interval : again ? Math.max(interval, 5) : 1);
}

function status(element, text, level) {
  element.className = `status ${level}`;
  element.textContent = text;
  return element;
}

const badge = (text, level) => status(h('span'), text, level);

function render() {
  status($('#summary'), state.summary.text, state.summary.level).hidden = false;
  $('#meta').textContent = `up ${state.uptime} · ${state.clock}`;
  $('#window').textContent = `Mbps, last ${history.span / 60e3} min`;
  renderInterfaces();
  renderServices();
  renderCaptures();
}

// The rows are created once, so the chart under the pointer is not replaced.
const rows = new Map();
function renderInterfaces() {
  const box = $('#interfaces');
  if (!box.children.length) {
    for (const { name, role } of state.interfaces) {
      const rate = (key) => h('div', { class: 'rate' }, h('b'), h('small', {}, h('i', { class: `key ${key}` }), key.toUpperCase()));
      const row = { status: h('span'), rx: rate('rx'), tx: rate('tx') };
      rows.set(name, row);
      box.append(h('div', { class: 'interface' }, h('div', {}, h('b', {}, name), h('span', { class: 'role' }, role)),
        row.status, ...history.chart(name), row.rx, row.tx));
    }
  }
  for (const i of state.interfaces) {
    const row = rows.get(i.name);
    status(row.status, i.status, i.level);
    for (const key of ['rx', 'tx']) $('b', row[key]).textContent = state.measured ? i[key].toFixed(1) : '–';
  }
}

function renderServices() {
  const line = (service, control) => {
    const [text, level] = STATES[service.state];
    return h('div', { class: 'service' }, h('div', {}, h('b', {}, service.label), h('span', { class: 'detail' }, service.detail)),
      badge(text, level), control);
  };
  $('#start').disabled = busy || state.services.every((service) => service.state === 'on');
  const focused = document.activeElement?.dataset?.key;
  $('#services').replaceChildren(
    ...state.services.map((service, i) => line(service, h('button', {
      role: 'switch', 'aria-checked': String(!service.turnOn), 'aria-label': service.label, title: `${service.label} (${i + 1})`,
      'data-key': i + 1, disabled: busy,
    }))),
    // No switch: turning it off would disconnect the monitored device
    line(state.bridge, null));
  if (focused) $(`#services [data-key="${focused}"]`)?.focus();
}

function meter(fraction, level) {
  return h('div', { class: `meter ${level}` }, h('i', { style: `width:${Math.min(100, Math.max(fraction > 0 ? 1 : 0, fraction * 100))}%` }));
}

function renderCaptures() {
  const { captures, archived, disk, limit } = state;
  const recording = state.services[0].state === 'on';
  const row = (name, ...content) => h('div', {}, h('dt', {}, name), h('dd', {}, ...content));
  const full = disk && 1 - disk.free / disk.total;
  $('#captures').replaceChildren(
    row('Folder', state.folder),
    row(recording ? 'Current file' : 'Latest file', captures.count ? `${captures.latest} · ${size(captures.newest)}` : 'None yet'),
    // Staying near the limit is normal: the cleanup only removes what exceeds it.
    row('Used', h('b', {}, size(captures.size)), ` of ${size(limit)}, ${files(captures.count)}`,
      archived.count > 0 && ` · ${size(archived.size)} archived`, meter(captures.size / limit, captures.size > limit * 1.05 ? 'bad' : '')),
    disk && row('Disk', h('b', {}, size(disk.free)), ` free of ${size(disk.total)}`,
      meter(full, full >= 0.9 ? 'bad' : full >= 0.7 ? 'warning' : '')));
}

// ---------------------------------------------------------------- actions

async function act(question, action, work) {
  if (busy || !(await ask(question, action))) return;
  const mine = session;
  busy = true;
  renderServices();
  say('Working…', 0);
  let result;
  try {
    result = await work();
  } catch (error) {
    result = `Error: ${error}`;
  }
  busy = false;
  if (mine !== session) return;
  say(result, 8000);
  await pending; // It may have started before the change
  refresh();
}

function installed(service) {
  if (service.state !== 'missing') return true;
  say(`${service.label} is not installed. Run scripts/05-install-capture.sh on the server first.`);
  return false;
}

function toggle(service) {
  if (!installed(service)) return;
  const on = service.turnOn;
  act(service.question, on ? 'Turn on' : 'Turn off', async () => {
    await api.Switch(service.key, on);
    return `${service.label}: ${on ? 'on' : 'off'}`;
  });
}

function startAll() {
  const off = state.services.filter((service) => service.state !== 'on');
  if (!off.length) {
    say('Everything is already on');
    return;
  }
  if (!off.every(installed)) return;
  const line = ({ key, label }) => `• ${label}${key === 'port' ? ': connect only a computer, never a switch' : ''}`;
  act(`Start the capture and turn on everything?\n\n${off.map(line).join('\n')}`, 'Start all', async () => {
    await api.StartAll();
    return 'Everything is on';
  });
}

function archive() {
  const { count, size: total } = state.captures;
  if (!count) {
    say('There are no captures to archive');
    return;
  }
  act(`Archive ${files(count)} (${size(total)})? This turns off the recording and the mon0 copy.`, 'Archive',
    async () => `Archived as ${await api.Archive()}. Turn on the recording when you want to start again.`);
}

// ---------------------------------------------------------------- sheets

const LANGUAGES = {
  en: { name: 'English', copy: 'Copy', copied: 'Copied', back: '‹ Captures' },
  es: { name: 'Español', copy: 'Copiar', copied: 'Copiado', back: '‹ Capturas' },
};

// load returns the instructions in a language. back is where they were opened from.
async function guide(load, back) {
  const { title, intro, sections } = await load(language);
  const words = LANGUAGES[language];
  const choose = async (code) => {
    language = code;
    await guide(load, back);
    $('#sheet [aria-pressed=true]').focus();
    try {
      await api.SetLanguage(code);
    } catch (error) {
      say(`The language could not be saved: ${error}`);
    }
  };
  sheet(title, h('div', { lang: language },
    h('div', { class: 'title' },
      h('p', {}, back && h('button', { onclick: back }, words.back), back && ' ', intro),
      h('div', { class: 'languages', role: 'group', 'aria-label': 'Language' }, ...Object.entries(LANGUAGES).map(([code, { name }]) =>
        h('button', { lang: code, 'aria-pressed': String(code === language), onclick: () => choose(code) }, name)))),
    ...sections.map((section) => h('section', { class: 'commands' },
      h('h3', {}, section.title), section.note && h('small', {}, section.note),
      ...section.commands.map((command) => h('div', { class: 'command' }, h('code', {}, command),
        h('button', { onclick: async () => { await window.runtime.ClipboardSetText(command); say(words.copied, 1500); } }, words.copy)))))));
}

const showCommands = () => guide((code) => api.Commands('', code));
const showAnalyzer = () => guide((code) => api.Analyzer(code));

async function browse() {
  let list;
  try {
    list = await api.Captures();
  } catch (error) {
    say(`Error: ${error}`);
    return;
  }
  const progress = h('div', { id: 'download' });
  const body = h('tbody');
  const more = h('button', { onclick: () => add() }, 'Show more');
  let shown = 0;
  const add = () => {
    body.append(...list.slice(shown, shown += PAGE).map((file) => h('tr', {},
      h('td', {}, file.name), h('td', {}, file.archived ? 'Archived' : ''), h('td', { class: 'number' }, size(file.size)),
      h('td', { class: 'number' }, file.modified),
      h('td', {}, h('button', { class: 'download', disabled: downloading, onclick: () => download(file, progress) }, 'Download'), ' ',
        h('button', { onclick: () => guide((code) => api.Commands(file.path, code), browse) }, 'Commands')))));
    more.hidden = shown >= list.length;
  };
  add();
  sheet(`Captures (${list.length})`, progress, list.length
    ? h('table', {}, h('thead', {}, h('tr', {}, h('th', {}, 'File'), h('th'), h('th', { class: 'number' }, 'Size'), h('th', { class: 'number' }, 'Modified'), h('th'))), body)
    : h('p', {}, 'No captures yet'), more);
}

let downloading = false;
async function download(file, box) {
  const buttons = (off) => { downloading = off; document.querySelectorAll('.download').forEach((button) => { button.disabled = off; }); };
  const text = h('span', {}, file.name);
  const bar = meter(0, '');
  const stop = window.runtime.EventsOn('download', ({ done, total }) => {
    text.textContent = `${file.name} · ${size(done)} of ${size(total)}`;
    $('i', bar).style.width = `${total ? 100 * done / total : 100}%`;
    if (!box.children.length) box.replaceChildren(h('div', { class: 'title' }, text, h('button', { onclick: () => api.CancelDownload() }, 'Cancel')), bar);
  });
  buttons(true);
  try {
    const saved = await api.Download(file.path);
    if (saved) say(`Saved in ${saved}`, 8000);
  } catch (error) {
    say(`Error: ${error}`, 8000);
  }
  stop();
  buttons(false);
  box.replaceChildren();
}

// ---------------------------------------------------------------- keyboard

// The same keys as the terminal dashboard
const KEYS = {
  a: startAll, x: archive, c: browse, h: showCommands, f: showAnalyzer, r: refresh,
  t: () => $('#refresh').focus(),
  ...Object.fromEntries([1, 2, 3, 4].map((n) => [n, () => toggle(state.services[n - 1])])),
};

document.addEventListener('keydown', (event) => {
  if (event.metaKey || event.ctrlKey || event.altKey || !state || event.target.matches('input, select')) return;
  const open = $('dialog[open]');
  if (open) {
    if (event.key === 'q' || (open.id === 'ask' && event.key === 'n')) open.close('');
    if (open.id === 'ask' && event.key === 'y') open.close('yes');
    return;
  }
  if (KEYS[event.key]) {
    event.preventDefault();
    KEYS[event.key]();
  }
});
document.addEventListener('click', (event) => {
  const key = event.target.closest('[data-key]')?.dataset.key;
  if (key && state) KEYS[key]();
});

$('#refresh').addEventListener('change', async (event) => {
  interval = Number(event.target.value);
  history.setInterval(interval);
  event.target.blur();
  timer = later(interval);
  try {
    await api.SetRefresh(interval);
  } catch (error) {
    say(`Refresh every ${interval}s, but it could not be saved: ${error}`);
  }
});

// ---------------------------------------------------------------- start

const [settings, choices, environment] = await Promise.all([api.Settings(), api.RefreshChoices(), window.runtime.Environment()]);
document.documentElement.dataset.platform = environment.platform;
interval = settings.refresh;
language = settings.language;
history.setInterval(interval);
$('#refresh').append(...choices.map((seconds) => h('option', { value: seconds, selected: seconds === interval }, `${seconds} s`)));
for (const name of ['host', 'user', 'keyFile', 'auth']) form[name].value = settings.login[name] || (name === 'auth' ? 'auto' : '');
form.port.value = settings.login.port || '';
showAuth();
showLogin();
(form.host.value ? $('#connect') : form.host).focus();
