// node ssh.e2e.cjs MAIN_PORT CHILD_PORT MAIN_PID SSH_PORT   (started by run.ps1)
// End-to-end part two: an SSH tab with its file panel, the tree's "Open in separate window",
// real mouse drags in both directions (Windows), and a crashing main process.
const { chromium } = require('playwright-core');
const { execSync } = require('node:child_process');
const path = require('node:path');

const [mainPort, childPort, mainPid, sshPort] = process.argv.slice(2);
const results = [];
function check(name, ok, detail = '') {
  results.push({ name, ok });
  console.log(`${ok ? 'PASS' : 'FAIL'}  ${name}${detail ? '  -- ' + detail : ''}`);
}
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const win = (args) =>
  execSync(`powershell -NoProfile -ExecutionPolicy Bypass -File "${path.join(__dirname, 'win.ps1')}" ${args}`).toString().trim();

async function cdpState(port) {
  try {
    await (await fetch(`http://127.0.0.1:${port}/json/version`)).text();
    return true;
  } catch {
    return false;
  }
}
async function until(fn, timeoutMs, step = 250) {
  const end = Date.now() + timeoutMs;
  while (Date.now() < end) {
    if (await fn()) return true;
    await sleep(step);
  }
  return false;
}
async function connect(port) {
  const b = await chromium.connectOverCDP(`http://127.0.0.1:${port}`);
  const ctx = b.contexts()[0];
  await until(async () => ctx.pages().length > 0, 10000);
  return ctx.pages()[0];
}
const text = (page) => page.evaluate(() => [...document.querySelectorAll('.xterm-rows')].map((e) => e.innerText).join('\n'));
const waitText = (page, s, ms = 15000) => until(async () => (await text(page)).includes(s), ms, 200);
async function type(page, s) {
  await page.locator('.xterm-helper-textarea').first().focus();
  await page.keyboard.type(s);
  await page.keyboard.press('Enter');
}
function childPid() {
  const ps = "Get-CimInstance Win32_Process -Filter \\\"Name='xqs-e2e.exe'\\\" | Where-Object { $_.CommandLine -like '*--detached-window*' } | Select-Object -ExpandProperty ProcessId";
  return Number(execSync(`powershell -NoProfile -Command "${ps}"`).toString().trim().split(/\r?\n/)[0] || 0);
}
const rect = (pid) => win(`rect ${pid}`).split(' ').map(Number);

(async () => {
  let main = await connect(mainPort);
  await main.waitForSelector('[aria-label="Master password"]', { timeout: 30000 });
  await main.fill('[aria-label="Master password"]', 'E2e-Master-Pass-1!');
  await main.fill('[aria-label="Confirm master password"]', 'E2e-Master-Pass-1!');
  await main.check('input[type=checkbox]');
  await main.click('button:has-text("Create vault")');
  await main.waitForSelector('button:has-text("Done"):not([disabled])', { timeout: 30000 });
  await main.click('button:has-text("Done")');
  await sleep(1000);

  const unlock = async () => {
    await main.evaluate(() => window.go.main.App.LockVault());
    await main.fill('[aria-label="Master password or recovery key"]', 'E2e-Master-Pass-1!');
    await main.click('button:has-text("Unlock")');
    await main.waitForSelector('input[placeholder="Search connections..."]', { timeout: 20000 });
    await sleep(1000);
  };
  await unlock();
  // Setup through the bindings, not under test here: one SSH connection with a stored password.
  await main.evaluate(async (port) => {
    const app = window.go.main.App;
    const pw = await app.ImportPassword('E2e-Ssh-Pass-1', 'e2e');
    await app.SaveConnection({ id: '', folderId: '', name: 'e2e-ssh', host: '127.0.0.1', port: Number(port), order: 0, protocol: 'ssh',
      users: [{ id: 'u1', username: 'tester', authMethod: 'password', passAuth: { passwordId: pw } }], defaultUserId: 'u1' });
  }, sshPort);
  await unlock();
  await main.waitForSelector('[role=treeitem]', { timeout: 20000 });

  // 1. The tree's context menu connects first, then moves the session once it is ready.
  await main.locator('[role=treeitem]', { hasText: /(^| )e2e-ssh( |$)/ }).first().click({ button: 'right' });
  await main.click('button:has-text("Open in separate window")');
  const hk = main.locator('button:has-text("Add to Known Hosts")');
  if (await hk.waitFor({ timeout: 15000 }).then(() => true, () => false)) await hk.click();
  check('"Open in separate window" on a closed connection opens a window', await until(() => cdpState(childPort), 30000));
  let child = await connect(childPort);
  await child.waitForSelector('.detached-window', { timeout: 20000 });
  check('the SSH session is in it', await waitText(child, 'e2e-shell$', 20000));
  check('with its file panel toggle, since SSH has a file browser',
    await child.locator('button[title="Hide files"]').waitFor({ timeout: 10000 }).then(() => true, () => false));
  check('and the file panel lists the remote directory',
    await until(async () => (await child.locator('.files-column [role=treeitem], .files-column .tree-row, .files-column li').count()) > 0, 15000));
  await type(child, 'hello-from-child');
  check('typing in the detached SSH tab reaches the server', await waitText(child, 'hello-from-child'));

  // 2. Drag the window back by its title bar and drop it on the main window.
  const cpid = childPid();
  const [cl, ct, cr] = rect(cpid);
  const [ml, mt, mr, mb] = rect(mainPid);
  win(`front ${cpid}`);
  win(`drag ${Math.round((cl + cr) / 2)} ${ct + 12} ${Math.round((ml + mr) / 2)} ${Math.round((mt + mb) / 2)}`);
  check('dropping the window on the main window returns the tab', await until(async () => !(await cdpState(childPort)), 15000));
  check('the returned SSH tab kept its screen', await waitText(main, 'hello-from-child'));

  // 3. Drag the tab out of the main window by its tab.
  const tab = await main.locator('.tile-tab-bar .tab').first().boundingBox();
  const [sw] = win('screen').split(' ').map(Number);
  const dpr = await main.evaluate(() => window.devicePixelRatio);
  const [ml2, mt2, mr2] = rect(mainPid);
  const fromX = Math.round(ml2 + (tab.x + tab.width / 2) * dpr + 8);
  const fromY = Math.round(mt2 + (tab.y + tab.height / 2) * dpr + 31 * dpr);
  const toX = Math.min(sw - 40, mr2 + 200);
  win(`drag ${fromX} ${fromY} ${toX} ${fromY + 60}`);
  const out = await until(() => cdpState(childPort), 20000);
  check('dragging a tab out of the main window detaches it', out, out ? '' : `from=(${fromX},${fromY}) to=(${toX}) screen=${sw}`);

  // 4. The main process dies: its windows must not linger with a dead pipe.
  if (out) {
    child = await connect(childPort);
    await child.waitForSelector('.detached-window', { timeout: 20000 });
    await waitText(child, 'hello-from-child');
    const orphan = childPid();
    execSync(`taskkill /F /PID ${mainPid}`);
    const gone = await until(async () => {
      try {
        execSync(`powershell -NoProfile -Command "Get-Process -Id ${orphan} -ErrorAction Stop | Out-Null"`);
        return false;
      } catch {
        return true;
      }
    }, 15000);
    check('a detached window exits when the main process is gone', gone);
  }

  const failed = results.filter((r) => !r.ok);
  console.log(`\n${results.length - failed.length}/${results.length} passed`);
  process.exit(failed.length ? 1 : 0);
})().catch((e) => {
  console.error('E2E aborted:', e.message);
  process.exit(2);
});
