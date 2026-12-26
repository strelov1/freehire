// Journey: a contact block in the reader's own language beside someone else's phone, a double
// press on Autofill, and Stop.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

const LABELS = [
  'Nombre*',
  'Apellidos*',
  'Correo electrónico*',
  'Teléfono móvil*',
  'Ciudad',
  'Teléfono (contacto de emergencia)',
  '¿Cuántos años de experiencia tienes?',
];
const FORM = `<!doctype html><title>Solicitud</title><h1>Solicitud</h1><form>
${LABELS.map((label, i) => `<p><label for="f${i}">${label}</label> <input id="f${i}"></p>`).join('\n')}
<p><label for="cv">CV*</label> <input id="cv" type="file"></p></form>`;

// The step LinkedIn showed a Spanish-speaking member.
const EASY_APPLY = readFileSync(
  new URL('../../../../extension/lib/fixtures/linkedin-easy-apply-step1-contact.html', import.meta.url),
  'utf8',
);

// Postings the stand's seed knows: the panel offers Autofill on no other page.
const JOB = 'https://boards.greenhouse.io/freehire-verification/jobs';

const answers = (page) =>
  page.evaluate(() => [...document.querySelectorAll('form input:not([type=file])')].map((i) => i.value));

export default async function drive({ panel, show, shot, sleep, person }) {
  let page = await show(FORM, `${JOB}/1`);
  await panel.press('Autofill', { times: 2 });
  await panel.sees('✓ Autofilled 5 fields');
  const filled = ['Quinn', 'Avery Tester', person.email, person.phone, person.location, '', ''];
  assert.deepEqual(await answers(page), filled);
  await page.fill('#f5', '+34 600 000 000');
  await page.fill('#f6', '7');
  // One answer to keep: the years. The other person's number is not one.
  await panel.press('Save my answers (1)');
  await panel.sees('Save to your profile');
  const [, offered] = (await panel.text()).split('Save to your profile');
  assert.match(offered, /años de experiencia/);
  assert.doesNotMatch(offered, /emergencia/);
  await shot('1-double-press');

  page = await show(FORM, `${JOB}/2`);
  await panel.press('Autofill');
  await sleep(700);
  await panel.press('Stop');
  await panel.sees('Stopped after');
  assert.ok((await answers(page)).filter(Boolean).length < 5, 'Stop left the rest empty');
  await shot('2-stopped');

  page = await show(EASY_APPLY, `${JOB}/3`);
  await panel.press('Autofill');
  await panel.sees('✓ Autofilled');
  assert.equal(await page.locator('dialog input[type=tel]').inputValue(), person.phone);
  await shot('3-easy-apply');
}
