// node local.e2e.cjs MAIN_PORT CHILD_PORT EXE_DIR   (started by run.ps1)
// End-to-end: detached windows (ADR-024) driven through the real UI of a real build.
const { chromium } = require('playwright-core');
const { execSync } = require('node:child_process');

const [mainPort, childPort, exeDir] = process.argv.slice(2);
const results = [];
function check(name, ok, detail = '') {
  results.push({ name, ok, detail });
  console.log(`${ok ? 'PASS' : 'FAIL'}  ${name}${detail ? '  -- ' + detail : ''}`);
}
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

async function cdpUp(port, timeoutMs) {
  const end = Date.now() + timeoutMs;
  while (Date.now() < end) {
    try {
      await (await fetch(`http://127.0.0.1:${port}/json/version`)).text();
      return true;
    } catch {
      await sleep(250);
    }
  }
  return false;
}

async function cdpDown(port, timeoutMs) {
  const end = Date.now() + timeoutMs;
  while (Date.now() < end) {
    try {
      await (await fetch(`http://127.0.0.1:${port}/json/version`)).text();
      await sleep(250);
    } catch {
      return true;
    }
  }
  return false;
}

async function connect(port) {
  const browser = await chromium.connectOverCDP(`http://127.0.0.1:${port}`);
  const ctx = browser.contexts()[0];
  let page = ctx.pages()[0];
  for (let i = 0; !page && i < 40; i++) {
    await sleep(250);
    page = ctx.pages()[0];
  }
  return { browser, page };
}

async function terminalText(page) {
  return page.evaluate(() => [...document.querySelectorAll('.xterm-rows')].map((e) => e.innerText).join('\n'));
}

async function waitText(page, needle, timeoutMs = 15000) {
  const end = Date.now() + timeoutMs;
  while (Date.now() < end) {
    if ((await terminalText(page)).includes(needle)) return true;
    await sleep(200);
  }
  return false;
}

async function typeInTerminal(page, text) {
  await page.locator('.xterm-helper-textarea').first().focus();
  await page.keyboard.type(text);
  await page.keyboard.press('Enter');
}

async function tabCount(page) {
  return page.locator('.tile-tab-bar .tab').count();
}

async function childPid() {
  const ps = "Get-CimInstance Win32_Process -Filter \\\"Name='xqs-e2e.exe'\\\" | Where-Object { $_.CommandLine -like '*--detached-window*' } | Select-Object -ExpandProperty ProcessId";
  const out = execSync(`powershell -NoProfile -Command "${ps}"`).toString().trim();
  return Number(out.split(/\r?\n/)[0] || 0);
}

async function onboard(page) {
  await page.waitForSelector('[aria-label="Master password"]', { timeout: 30000 });
  await page.fill('[aria-label="Master password"]', 'E2e-Master-Pass-1!');
  await page.fill('[aria-label="Confirm master password"]', 'E2e-Master-Pass-1!');
  await page.check('input[type=checkbox]');
  await page.click('button:has-text("Create vault")');
  await page.waitForSelector('button:has-text("Done"):not([disabled])', { timeout: 30000 });
  await page.click('button:has-text("Done")');
  await page.waitForTimeout(1500);
}

async function detachActiveTab(main) {
  await main.locator('button[title="Open in separate window"]').first().click();
  if (!(await cdpUp(childPort, 30000))) return null;
  const child = await connect(childPort);
  await child.page.waitForSelector('.detached-window', { timeout: 20000 });
  return child;
}

(async () => {
  if (!(await cdpUp(mainPort, 60000))) throw new Error('main window CDP never came up');
  const { page: main } = await connect(mainPort);
  await onboard(main);

  // A local terminal: the tab kind that needs no server, through the same pipeline as SSH.
  await main.keyboard.press('Control+Shift+T');
  await main.waitForSelector('.xterm-rows', { timeout: 20000 });
  await sleep(2500);
  await typeInTerminal(main, 'echo DETACH-MARK-1');
  check('main terminal works', await waitText(main, 'DETACH-MARK-1'));

  // 1. Detach by button: the window opens on the same screen, and the tab leaves the grid.
  let child = await detachActiveTab(main);
  check('detach opens a separate window', !!child);
  if (!child) throw new Error('no child window');
  check('the window shows the scrollback it was handed', await waitText(child.page, 'DETACH-MARK-1'));
  check('the tab left the main grid', (await tabCount(main)) === 0, `tabs=${await tabCount(main)}`);

  // 2. Input and output now run through the window, the session still lives in the main process.
  await typeInTerminal(child.page, 'echo CHILD-MARK-2');
  check('the detached terminal takes input and shows output', await waitText(child.page, 'CHILD-MARK-2'));
  check('the main window does not draw the detached tab', !(await terminalText(main)).includes('CHILD-MARK-2'));

  // 3. Return by button: the window goes away, the tab comes back with everything it showed.
  await child.page.locator('button[title="Return to main window"]').click();
  check('return closes the separate window', await cdpDown(childPort, 15000));
  await main.waitForSelector('.xterm-rows', { timeout: 15000 });
  check('the returned tab shows what it showed before it left', await waitText(main, 'DETACH-MARK-1'));
  check('and what it showed while it was away', await waitText(main, 'CHILD-MARK-2'));
  await typeInTerminal(main, 'echo BACK-MARK-3');
  check('the returned terminal is live', await waitText(main, 'BACK-MARK-3'));

  // 4. The OS close button asks; Cancel keeps the window, "Return" brings the tab home.
  child = await detachActiveTab(main);
  await child.page.evaluate(() => window.runtime.Quit());
  const asked = await child.page.waitForSelector('text=Close this window?', { timeout: 8000 }).then(() => true, () => false);
  check('closing the window asks first', asked);
  if (asked) {
    await child.page.click('button:has-text("Cancel")');
    await sleep(800);
    check('Cancel keeps the window and its tab', (await cdpUp(childPort, 1000)) && (await terminalText(child.page)).includes('BACK-MARK-3'));
    await child.page.evaluate(() => window.runtime.Quit());
    await child.page.waitForSelector('text=Close this window?', { timeout: 8000 });
    await child.page.locator('.dialog-actions button.primary').click();
    check('"Return to main window" in the close dialog returns the tab', await cdpDown(childPort, 15000));
    check('the tab is back after the close dialog', await waitText(main, 'BACK-MARK-3'));
  }

  // 5. A crashed window must not lose the tab.
  child = await detachActiveTab(main);
  await typeInTerminal(child.page, 'echo CRASH-MARK-4');
  await waitText(child.page, 'CRASH-MARK-4');
  const pid = await childPid();
  check('found the window process', pid > 0, `pid=${pid}`);
  if (pid) execSync(`taskkill /F /PID ${pid}`);
  await sleep(2500);
  check('a killed window gives its tab back', (await tabCount(main)) === 1, `tabs=${await tabCount(main)}`);
  check('with what it showed before the crash', await waitText(main, 'CRASH-MARK-4'));

  // 6. Locking the vault returns the tab first, then closes the window.
  child = await detachActiveTab(main);
  await main.evaluate(() => window.go.main.App.LockVault());
  check('the lock closes the separate window', await cdpDown(childPort, 15000));
  check('the main window is locked', await main.waitForSelector('[aria-label="Master password or recovery key"]', { timeout: 15000 }).then(() => true, () => false));

  const failed = results.filter((r) => !r.ok);
  console.log(`\n${results.length - failed.length}/${results.length} passed`);
  process.exit(failed.length ? 1 : 0);
})().catch((e) => {
  console.error('E2E aborted:', e.message);
  process.exit(2);
});
