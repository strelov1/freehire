import { describe, expect, it, vi } from 'vitest';
import { InMemoryLogRecordExporter } from '@opentelemetry/sdk-logs';
import { createErrorTelemetry, installErrorListeners } from './errorTelemetry';

describe('error telemetry', () => {
  it('delivers sanitized exceptions with service identity', async () => {
    const exporter = new InMemoryLogRecordExporter();
    const telemetry = createErrorTelemetry({
      endpoint: 'http://localhost/v1/logs',
      service: 'freehire-web',
      environment: 'test',
      version: 'abc',
      exporter,
    });
    const error = new TypeError(
      'failed https://alice:secret@host.test/path?token=secret#private alice@example.com Bearer abc123',
    );
    error.stack = `${error.message}\n at https://host.test/app.js?token=secret:1:2`;
    telemetry?.capture(error);
    await telemetry?.flush();
    const [record] = exporter.getFinishedLogRecords();
    if (!record) throw new Error('Expected one exported exception');
    expect(record.resource.attributes).toMatchObject({
      'service.name': 'freehire-web',
      'service.version': 'abc',
      'deployment.environment.name': 'test',
    });
    expect(record.severityText).toBe('ERROR');
    expect(record.attributes).toMatchObject({
      'exception.type': 'TypeError',
      'event.name': 'exception',
    });
    expect(JSON.stringify(record.attributes)).not.toMatch(/alice|secret|abc123|private/);
    expect(record.attributes['exception.stacktrace']).toContain('app.js');
    await telemetry?.shutdown();
  });
  it('filters expected noise, deduplicates and bounds event volume', async () => {
    const exporter = new InMemoryLogRecordExporter();
    const telemetry = createErrorTelemetry({
      endpoint: 'http://localhost/v1/logs',
      service: 'freehire-web',
      exporter,
    });
    telemetry?.capture(new Error('Failed to fetch'));
    telemetry?.capture({ name: 'AbortError', message: 'cancelled' });
    const error = new Error('a defect');
    telemetry?.capture(error);
    telemetry?.capture(error);
    for (let i = 0; i < 100; i++) telemetry?.capture(new Error(`defect ${i}`));
    await telemetry?.flush();
    expect(exporter.getFinishedLogRecords()).toHaveLength(20);
    await telemetry?.shutdown();
  });
  it('reports noise the caller vouches broke the page, tagged with its error code', async () => {
    const exporter = new InMemoryLogRecordExporter();
    const telemetry = createErrorTelemetry({ endpoint: 'http://localhost/v1/logs', service: 'freehire-web', exporter });
    const chunk = new TypeError('Importing a module script failed.');
    telemetry?.capture(chunk);
    telemetry?.capture(chunk, { reportNoise: true, errorId: 'ab12cd34' });
    await telemetry?.flush();
    const records = exporter.getFinishedLogRecords();
    expect(records).toHaveLength(1);
    expect(records[0]?.attributes).toMatchObject({
      'exception.message': 'Importing a module script failed.',
      'error.id': 'ab12cd34',
    });
    await telemetry?.shutdown();
  });
  it('is inert without configuration', () => {
    expect(createErrorTelemetry({ service: 'freehire-web' })).toBeUndefined();
  });
  it.each([
    ['/jobs', '/jobs'],
    ['/booking/example-credential', '/booking/[token]'],
    ['/book%69ng/example-credential', '/booking/[token]'],
  ])('tags browser events on %s with the sanitized page URL and user agent', async (path, expectedPath) => {
    const exporter = new InMemoryLogRecordExporter();
    const telemetry = createErrorTelemetry({
      endpoint: 'http://localhost/v1/logs',
      service: 'freehire-web',
      exporter,
    });
    const page = new URL(`https://freehire.me${path}?q=secret&ref=token-private#fragment`);
    vi.stubGlobal('window', {
      location: page,
      navigator: { userAgent: 'Mozilla/5.0 (test-agent) Chrome ExtensionBot/1.0' },
    });
    try {
      const error = new Error(`appendChild defect at ${page.href}`);
      telemetry?.capture(error);
      await telemetry?.flush();
      const [record] = exporter.getFinishedLogRecords();
      if (!record) throw new Error('Expected one exported exception');
      expect(record.attributes).toMatchObject({
        url: `https://freehire.me${expectedPath}`,
        user_agent: 'Mozilla/5.0 (test-agent) Chrome ExtensionBot/1.0',
      });
      expect(JSON.stringify(record.attributes)).not.toMatch(/example-credential|token-private|fragment/);
    } finally {
      vi.unstubAllGlobals();
      await telemetry?.shutdown();
    }
  });
  it('omits browser fields where no window exists (SSR)', async () => {
    const exporter = new InMemoryLogRecordExporter();
    const telemetry = createErrorTelemetry({
      endpoint: 'http://localhost/v1/logs',
      service: 'freehire-web-ssr',
      exporter,
    });
    telemetry?.capture(new Error('ssr defect'));
    await telemetry?.flush();
    const [record] = exporter.getFinishedLogRecords();
    if (!record) throw new Error('Expected one exported exception');
    expect(record.attributes).not.toHaveProperty('url');
    expect(record.attributes).not.toHaveProperty('user_agent');
    await telemetry?.shutdown();
  });
});

it.each(['absolute', 'same-origin'])('exports protobuf over HTTP to a %s receiver URL', async (endpointKind) => {
  const { createServer } = await import('node:http');
  let contentType = '';
  let path = '';
  let body = Buffer.alloc(0);
  const server = createServer(async (request, response) => {
    contentType = request.headers['content-type'] || '';
    path = request.url || '';
    for await (const chunk of request) body = Buffer.concat([body, chunk]);
    response.writeHead(200, { 'Content-Type': 'application/x-protobuf' });
    response.end();
  });
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
  const address = server.address();
  if (!address || typeof address === 'string') throw new Error('Missing server address');
  const origin = `http://127.0.0.1:${address.port}`;
  vi.stubGlobal('location', new URL(`${origin}/jobs`));
  const endpoint = endpointKind === 'absolute' ? `${origin}/v1/logs` : '/v1/logs';
  const telemetry = createErrorTelemetry({
    endpoint,
    service: 'freehire-web-ssr',
  });
  try {
    telemetry?.capture(new Error('wire-test-defect'));
    await telemetry?.flush();
    expect(path).toBe('/v1/logs');
    expect(contentType).toBe('application/x-protobuf');
    expect(body[0]).toBe(10);
    expect(body.toString()).toContain('freehire-web-ssr');
    expect(body.toString()).toContain('wire-test-defect');
  } finally {
    await telemetry?.shutdown();
    vi.unstubAllGlobals();
    await new Promise<void>((resolve, reject) => server.close((error) => (error ? reject(error) : resolve())));
  }
});

it('captures error and rejection events only when their provenance belongs to this app', async () => {
  const exporter = new InMemoryLogRecordExporter();
  const telemetry = createErrorTelemetry({
    endpoint: 'http://localhost/v1/logs',
    service: 'freehire-extension',
    exporter,
  });
  const target = new EventTarget();
  installErrorListeners(
    target,
    telemetry,
    (error, filename) =>
      filename.startsWith('chrome-extension://ours/') || Boolean(error.stack?.includes('chrome-extension://ours/')),
  );
  const host = new Event('error');
  Object.assign(host, {
    error: new Error('host-page-defect'),
    filename: 'https://host.test/app.js',
  });
  target.dispatchEvent(host);
  const own = new Event('error');
  Object.assign(own, {
    error: new Error('extension-defect'),
    filename: 'chrome-extension://ours/content.js',
  });
  target.dispatchEvent(own);
  const rejection = new Event('unhandledrejection');
  const error = new Error('extension-rejection');
  error.stack = 'Error: extension-rejection\n at chrome-extension://ours/content.js:1:1';
  Object.assign(rejection, { reason: error });
  target.dispatchEvent(rejection);
  await telemetry?.flush();
  const records = exporter.getFinishedLogRecords();
  expect(records.map((record) => record.attributes['exception.message'])).toEqual([
    'extension-defect',
    'extension-rejection',
  ]);
  await telemetry?.shutdown();
});

it('drops visitor browser-extension errors while keeping app defects', async () => {
  const exporter = new InMemoryLogRecordExporter();
  const telemetry = createErrorTelemetry({
    endpoint: 'http://localhost/v1/logs',
    service: 'freehire-web',
    exporter,
  });
  const target = new EventTarget();
  installErrorListeners(target, telemetry);
  const extensionType = new Event('unhandledrejection');
  const typeError = new TypeError("Cannot read properties of undefined (reading 'M_ID')");
  typeError.stack = `TypeError: Cannot read properties of undefined (reading 'M_ID')\n    at Y (chrome-extension://eppiocemhmnlbhjplcgkofciiegomcon/executors/200.js:1:761)\n    at E (chrome-extension://eppiocemhmnlbhjplcgkofciiegomcon/executors/200.js:1:1442)`;
  Object.assign(extensionType, { reason: typeError });
  target.dispatchEvent(extensionType);
  const extensionDom = new Event('error');
  const domError = new DOMException(
    "Failed to execute 'appendChild' on 'Node': This node type does not support this method.",
    'HierarchyRequestError',
  );
  domError.stack = `HierarchyRequestError: Failed to execute 'appendChild' on 'Node': This node type does not support this method.\n    at Cn (https://freehire.test/_app/immutable/chunks/app.js:1:1)\n    at Y (chrome-extension://eppiocemhmnlbhjplcgkofciiegomcon/executors/200.js:1:761)`;
  Object.assign(extensionDom, { error: domError });
  target.dispatchEvent(extensionDom);
  const defect = new Event('unhandledrejection');
  const appError = new TypeError('app defect');
  appError.stack = `TypeError: app defect\n    at render (https://freehire.test/_app/immutable/chunks/app.js:1:1)`;
  Object.assign(defect, { reason: appError });
  target.dispatchEvent(defect);
  await telemetry?.flush();
  const records = exporter.getFinishedLogRecords();
  expect(records.map((record) => record.attributes['exception.message'])).toEqual([domError.message, 'app defect']);
  await telemetry?.shutdown();
});

it('records primitive rejections and opaque thrown objects without serializing private fields', async () => {
  const exporter = new InMemoryLogRecordExporter();
  const telemetry = createErrorTelemetry({
    endpoint: 'http://localhost/v1/logs',
    service: 'freehire-web',
    exporter,
  });
  telemetry?.capture('unexpected alice@example.com token=private');
  telemetry?.capture(42);
  telemetry?.capture({
    response: 'private response',
    auth: 'private credential',
  });
  await telemetry?.flush();
  const records = exporter.getFinishedLogRecords();
  expect(records.map((record) => record.attributes['exception.type'])).toEqual(['string', 'number', 'object']);
  expect(records[0]?.attributes['exception.message']).toBe('unexpected [email] [redacted]');
  expect(records[1]?.attributes['exception.message']).toBe('42');
  expect(records[2]?.attributes['exception.message']).toBe('Non-Error exception');
  expect(JSON.stringify(records.map((record) => record.attributes))).not.toContain('private');
  await telemetry?.shutdown();
});

it('reports SvelteKit HttpErrors by status and message, with the route that threw them', async () => {
  const exporter = new InMemoryLogRecordExporter();
  const telemetry = createErrorTelemetry({
    endpoint: 'http://localhost/v1/logs',
    service: 'freehire-web-ssr',
    exporter,
  });
  // The shape SvelteKit passes to handleError for an app or framework error.
  const unavailable = { status: 503, message: 'Service unavailable' };
  telemetry?.capture(unavailable, { route: '/jobs/[slug]', method: 'GET', kitError: true });
  // The same failure on another route is a separate event, not a duplicate.
  telemetry?.capture(unavailable, { route: '/companies/[slug]', method: 'GET', kitError: true });
  telemetry?.capture({ status: 500 }, { kitError: true });
  // A look-alike rejection reason the caller did not vouch for stays opaque.
  telemetry?.capture({ status: 500, message: 'Applicant private' });
  await telemetry?.flush();
  const records = exporter.getFinishedLogRecords();
  expect(records.map((record) => record.attributes)).toEqual([
    expect.objectContaining({
      'exception.type': 'HttpError',
      'exception.message': 'HTTP 503: Service unavailable',
      'http.route': '/jobs/[slug]',
      'http.request.method': 'GET',
    }),
    expect.objectContaining({ 'http.route': '/companies/[slug]' }),
    expect.objectContaining({ 'exception.message': 'HTTP 500' }),
    expect.objectContaining({
      'exception.type': 'object',
      'exception.message': 'Non-Error exception',
    }),
  ]);
  expect(records[2]?.attributes).not.toHaveProperty('http.route');
  await telemetry?.shutdown();
});

it('redacts prefixed, quoted and Basic credential values before export', async () => {
  const exporter = new InMemoryLogRecordExporter();
  const telemetry = createErrorTelemetry({
    endpoint: 'http://localhost/v1/logs',
    service: 'freehire-web',
    exporter,
  });
  const error = new Error(
    'access_token=access-private refresh_token:refresh-private client_secret=client-private {"token":"json-private"} authorization: Basic dXNlcjpwYXNz',
  );
  error.stack = error.message;
  telemetry?.capture(error);
  await telemetry?.flush();
  const records = exporter.getFinishedLogRecords();
  expect(records).toHaveLength(1);
  const payload = JSON.stringify(records[0]?.attributes);
  for (const secret of ['access-private', 'refresh-private', 'client-private', 'json-private', 'dXNlcjpwYXNz'])
    expect(payload).not.toContain(secret);
  await telemetry?.shutdown();
});

it('keeps sanitized local SSR errors when the telemetry volume bound drops records', async () => {
  const local = vi.spyOn(console, 'error').mockImplementation(() => {});
  const exporter = new InMemoryLogRecordExporter();
  const telemetry = createErrorTelemetry({
    endpoint: 'http://localhost/v1/logs',
    service: 'freehire-web-ssr',
    exporter,
    logToConsole: true,
  });
  try {
    telemetry?.capture(new Error('Failed to fetch'));
    for (let i = 0; i < 21; i++) {
      const error = new Error(`defect ${i} access_token=local-private authorization: Basic dXNlcjpwYXNz`);
      error.stack = error.message;
      telemetry?.capture(error);
    }
    await telemetry?.flush();
    expect(exporter.getFinishedLogRecords()).toHaveLength(20);
    expect(local).toHaveBeenCalledTimes(21);
    expect(JSON.stringify(local.mock.calls)).not.toMatch(/local-private|dXNlcjpwYXNz/);
  } finally {
    await telemetry?.shutdown();
    local.mockRestore();
  }
});

it('handles Firefox and Safari extension stacks while retaining mixed stacks', () => {
  const capture = vi.fn();
  const target = new EventTarget();
  installErrorListeners(target, { capture });
  for (const stack of [
    'execute@moz-extension://visitor/content.js:1:2\n@moz-extension://visitor/content.js:3:4',
    'execute@safari-web-extension://visitor/content.js:1:2',
    'Error: injected\n at execute (chrome-extension://visitor/content.js:1:2)',
  ]) {
    const error = new Error('injected');
    error.stack = stack;
    target.dispatchEvent(Object.assign(new Event('error'), { error }));
  }
  expect(capture).not.toHaveBeenCalled();
  const mixed = new Error('mixed');
  mixed.stack =
    'render@https://freehire.test/_app/immutable/chunks/app.js:3:4\nexecute@moz-extension://visitor/content.js:1:2';
  target.dispatchEvent(Object.assign(new Event('error'), { error: mixed }));
  expect(capture).toHaveBeenCalledWith(mixed);
});

it('drops errors thrown inside an extension wrapper around a DOM method our code called', () => {
  const capture = vi.fn();
  const target = new EventTarget();
  installErrorListeners(target, { capture });
  // Production stack (2026-11-25): an extension patches appendChild and throws during hydration.
  const wrapped = new DOMException(
    "Failed to execute 'appendChild' on 'Node': This node type does not support this method.",
    'HierarchyRequestError',
  );
  wrapped.stack = [
    "HierarchyRequestError: Failed to execute 'appendChild' on 'Node': This node type does not support this method.",
    '    at u.proto.<computed> [as appendChild] (chrome-extension://visitor/executors/101.js:1:3567)',
    '    at wn (https://freehire.test/_app/immutable/chunks/BDwGBI6l.js:1:16908)',
    '    at oa (https://freehire.test/_app/immutable/chunks/DoJrUSKq.js:11:1736)',
  ].join('\n');
  const firefox = new DOMException('Node was not found', 'NotFoundError');
  firefox.stack =
    'execute@moz-extension://visitor/content.js:1:2\nrender@https://freehire.test/_app/immutable/chunks/app.js:3:4';
  for (const error of [wrapped, firefox]) target.dispatchEvent(Object.assign(new Event('error'), { error }));
  target.dispatchEvent(Object.assign(new Event('unhandledrejection'), { reason: wrapped }));
  expect(capture).not.toHaveBeenCalled();
});

it('keeps other errors that pass through an extension wrapper above our frames', () => {
  const capture = vi.fn();
  const target = new EventTarget();
  installErrorListeners(target, { capture });
  const ours = new TypeError("Cannot read properties of null (reading 'parentNode')");
  ours.stack = [
    "TypeError: Cannot read properties of null (reading 'parentNode')",
    '    at u.proto.<computed> [as appendChild] (chrome-extension://visitor/executors/101.js:1:3567)',
    '    at wn (https://freehire.test/_app/immutable/chunks/BDwGBI6l.js:1:16908)',
  ].join('\n');
  target.dispatchEvent(Object.assign(new Event('error'), { error: ours }));
  expect(capture).toHaveBeenCalledTimes(1);
});

it('drops errors whose every frame is a script injected into the page', () => {
  const capture = vi.fn();
  const target = new EventTarget();
  installErrorListeners(target, { capture });
  // Production stacks (2026-11-21): a wallet probe and an injected recursion, both attributed
  // to the document's URL because the injected code has no file of its own.
  const wallet = new TypeError("undefined is not an object (evaluating 'window.ethereum.selectedAddress = undefined')");
  wallet.stack = 'global code@https://freehire.test/jobs/senior-data-engineer-kitopi-ktkdoqgy:1:16';
  const recursion = new RangeError('Maximum call stack size exceeded.');
  recursion.stack = [
    '@https://freehire.test/signin:195:249',
    'Fk@https://freehire.test/mcp:236:392',
    'Dk@https://freehire.test/mcp:236:70',
  ].join('\n');
  const chromeInjected = new Error('injected');
  chromeInjected.stack = 'Error: injected\n    at https://freehire.test/jobs/a-job:12:5';
  for (const error of [wallet, recursion, chromeInjected]) {
    target.dispatchEvent(Object.assign(new Event('error'), { error }));
  }
  target.dispatchEvent(Object.assign(new Event('unhandledrejection'), { reason: recursion }));
  expect(capture).not.toHaveBeenCalled();

  // One frame in a module we ship keeps the stack: the injected code may have called ours.
  const ours = new TypeError('page defect');
  ours.stack =
    'render@https://freehire.test/_app/immutable/nodes/12.abc.js:1:2\n@https://freehire.test/jobs/a-job:236:70';
  target.dispatchEvent(Object.assign(new Event('error'), { error: ours }));
  expect(capture).toHaveBeenCalledWith(ours);
});

it('drops parse errors from scripts we did not ship while keeping our own', () => {
  const capture = vi.fn();
  const target = new EventTarget();
  installErrorListeners(target, { capture });
  for (const filename of ['https://freehire.test/jobs/some-job', '']) {
    const injected = new SyntaxError('Unexpected end of input');
    injected.stack = 'SyntaxError: Unexpected end of input';
    target.dispatchEvent(Object.assign(new Event('error'), { error: injected, filename }));
  }
  expect(capture).not.toHaveBeenCalled();
  const ours = new SyntaxError('Unexpected token');
  target.dispatchEvent(
    Object.assign(new Event('error'), {
      error: ours,
      filename: 'https://freehire.test/_app/immutable/chunks/app.js',
    }),
  );
  expect(capture).toHaveBeenCalledWith(ours);
  const runtime = new TypeError('page defect');
  target.dispatchEvent(
    Object.assign(new Event('error'), { error: runtime, filename: 'https://freehire.test/jobs/some-job' }),
  );
  expect(capture).toHaveBeenCalledWith(runtime);
});

it('preserves opaque errors and primitive rejection reporting without provenance', () => {
  const capture = vi.fn();
  const target = new EventTarget();
  installErrorListeners(target, { capture });
  const opaque = { stack: 123 };
  const unusual = Object.assign(new Error('unusual stack'), { stack: 123 });
  for (const error of [opaque, unusual]) {
    target.dispatchEvent(Object.assign(new Event('error'), { error }));
    expect(capture).toHaveBeenCalledWith(error);
  }
  target.dispatchEvent(Object.assign(new Event('unhandledrejection'), { reason: 'app rejection' }));
  expect(capture).toHaveBeenCalledWith('app rejection');
});

it('associates a guest sign-in exception with a separate informational outcome', async () => {
  const location = { origin: 'https://freehire.me', pathname: '/jobs' };
  vi.stubGlobal('window', { location, navigator: { userAgent: 'test' } });
  const exporter = new InMemoryLogRecordExporter();
  const id = '01696d08-2241-4e14-8db9-431653840816';
  const telemetry = createErrorTelemetry({
    endpoint: 'http://localhost/v1/logs',
    service: 'freehire-web',
    exporter,
    signinIncident: () => id,
  });
  try {
    const rejection = { email: 'private@example.com', token: 'private' };
    telemetry?.capture(rejection);
    location.pathname = '/signin';
    telemetry?.capture(rejection);
    telemetry?.reportSigninSession(id);
    await telemetry?.flush();
    const [unrelated, exception, session] = exporter.getFinishedLogRecords();
    expect(unrelated?.attributes).not.toHaveProperty(['signin.incident_id']);
    expect(exception?.attributes).toMatchObject({
      'event.name': 'exception',
      'exception.message': 'Non-Error exception',
      'signin.incident_id': id,
    });
    expect(JSON.stringify(exception?.attributes)).not.toContain('private');
    expect(session?.severityText).toBe('INFO');
    expect(session?.attributes).toEqual({ 'event.name': 'signin.session_observed', 'signin.incident_id': id });
  } finally {
    vi.unstubAllGlobals();
    await telemetry?.shutdown();
  }
});
