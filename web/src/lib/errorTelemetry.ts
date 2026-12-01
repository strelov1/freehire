import { SeverityNumber } from '@opentelemetry/api';
import { resourceFromAttributes } from '@opentelemetry/resources';
import { BatchLogRecordProcessor, LoggerProvider, type LogRecordExporter } from '@opentelemetry/sdk-logs';
import { OTLPLogExporter } from '@opentelemetry/exporter-logs-otlp-proto';
import { isTransientNoise } from './transientNoise.js';

interface ErrorTelemetryOptions {
  endpoint?: string;
  service: string;
  environment?: string;
  version?: string;
  exporter?: LogRecordExporter;
  logToConsole?: boolean;
  signinIncident?: () => string | undefined;
}

// Thrown objects, requests and rejection values can contain API responses or personal input.
function sanitize(value: string, limit: number): string {
  return value
    .slice(0, limit * 2)
    .replace(/(?:https?|file|chrome-extension|moz-extension):\/\/[^\s)"'<>]+/gi, (raw) => {
      try {
        const url = new URL(raw);
        const [, section = '', token] = url.pathname.split('/', 3);
        // Booking paths contain the access token itself, including in stack frames.
        const path = token && decodeURIComponent(section) === 'booking' ? '/booking/[token]' : url.pathname;
        return `${url.protocol}//${url.host}${path}`;
      } catch {
        return '[url]';
      }
    })
    .replace(/\bBearer\s+\S+/gi, 'Bearer [redacted]')
    .replace(/\b[A-Z0-9._%+-]+@[A-Z0-9.-]+\.[A-Z]{2,}\b/gi, '[email]')
    .replace(
      /\b[a-z0-9_-]*(?:token|password|passwd|secret|api[_-]?key|authorization|credentials?)["']?\s*[:=]\s*(?:"(?:\\.|[^"\\])*"?|'(?:\\.|[^'\\])*'?|(?:(?:basic|bearer)\s+)?[^\s,;"']+)/gi,
      '[redacted]',
    )
    .replace(/\beyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\b/g, '[token]')
    .slice(0, limit);
}

export function createErrorTelemetry(options: ErrorTelemetryOptions) {
  if (!options.endpoint) return undefined;
  let provider: LoggerProvider;
  try {
    provider = new LoggerProvider({
      resource: resourceFromAttributes({
        'service.name': options.service,
        'service.version': options.version || 'unknown',
        'deployment.environment.name': options.environment || 'development',
      }),
      logRecordLimits: {
        attributeCountLimit: 10,
        attributeValueLengthLimit: 8192,
      },
      processors: [
        new BatchLogRecordProcessor({
          exporter:
            options.exporter ??
            new OTLPLogExporter({
              url: options.endpoint,
              timeoutMillis: 3000,
              concurrencyLimit: 1,
            }),
          maxQueueSize: 20,
          maxExportBatchSize: 5,
          scheduledDelayMillis: 500,
          exportTimeoutMillis: 3000,
        }),
      ],
    });
  } catch {
    return undefined;
  }
  const logger = provider.getLogger('freehire.errors');
  const seen = new Set<string>();
  let windowStart = Date.now();
  return {
    // `kitError`: the caller vouches this is SvelteKit's { status, message } and not an
    // arbitrary object (a rejection reason may look the same and carry personal data).
    // `reportNoise`: the caller knows this failure already broke the page (handleError), so
    // the transient-noise filter must not hide it. `errorId` is the code the error page shows.
    capture(
      error: unknown,
      context: {
        route?: string | null;
        method?: string;
        kitError?: boolean;
        reportNoise?: boolean;
        errorId?: string;
      } = {},
    ) {
      try {
        if (!context.reportNoise && isTransientNoise(error)) return;
        if (error instanceof Error && /\[['"]@context['"]\]\.toLowerCase/.test(error.message)) return;
        let rawMessage = 'Non-Error exception';
        let type: string = typeof error;
        if (error instanceof Error) {
          rawMessage = error.message;
          type = error.name;
        } else if (['string', 'number', 'boolean', 'bigint'].includes(typeof error)) rawMessage = String(error);
        else if (context.kitError && isHttpError(error)) {
          // SvelteKit hands handleError an App.Error ({ status, message }), not an Error;
          // its message is the literal a load passed to error(), so it is safe to report.
          const detail = error.message;
          rawMessage = `HTTP ${error.status}${typeof detail === 'string' ? `: ${detail}` : ''}`;
          type = 'HttpError';
        }
        const route = context.route ? sanitize(context.route, 256) : '';
        const method = context.method ? sanitize(context.method, 16) : '';
        const message = sanitize(rawMessage, 1024);
        const stack = sanitize(error instanceof Error ? error.stack || '' : '', 8192);
        // Preserve a sanitized local copy before delivery bounds can drop an event.
        if (options.logToConsole) {
          try {
            const where = method || route ? ` [${[method, route].filter(Boolean).join(' ')}]` : '';
            console.error(`${stack || `${sanitize(type, 128)}: ${message}`}${where}`);
          } catch {
            /* Continue exporting if local logging fails. */
          }
        }
        const location = typeof window === 'undefined' ? undefined : window.location;
        const onSignin = location?.pathname === '/signin' || location?.pathname === '/signin/';
        const key = `${route || (onSignin ? '/signin' : '')}\n${message}\n${stack}`;
        const now = Date.now();
        if (now - windowStart >= 60_000) {
          windowStart = now;
          seen.clear();
        }
        if (seen.size >= 20 || seen.has(key)) return;
        seen.add(key);
        // The Location fields exclude credentials, query parameters, and fragments.
        const url = location ? sanitize(location.origin + location.pathname, 256) : '';
        const userAgent = typeof window === 'undefined' ? '' : sanitize(window.navigator.userAgent, 256);
        const signinIncident = onSignin ? options.signinIncident?.() : undefined;
        logger.emit({
          severityNumber: SeverityNumber.ERROR,
          severityText: 'ERROR',
          body: 'Unhandled exception',
          attributes: {
            'event.name': 'exception',
            'exception.type': sanitize(type, 128),
            'exception.message': message,
            'exception.stacktrace': stack,
            ...(route && { 'http.route': route }),
            ...(method && { 'http.request.method': method }),
            ...(url && { url }),
            ...(userAgent && { user_agent: userAgent }),
            ...(context.errorId && { 'error.id': sanitize(context.errorId, 64) }),
            ...(signinIncident && { 'signin.incident_id': signinIncident }),
          },
        });
      } catch {
        /* Reporting must never become an application error. */
      }
    },
    reportSigninSession(incidentID: string) {
      try {
        logger.emit({
          severityNumber: SeverityNumber.INFO,
          severityText: 'INFO',
          body: 'Signed-in session observed after sign-in page exception',
          attributes: {
            'event.name': 'signin.session_observed',
            'signin.incident_id': incidentID,
          },
        });
      } catch {
        /* Reporting must never become an application error. */
      }
    },
    async flush() {
      try {
        await provider.forceFlush({ timeoutMillis: 3000 });
      } catch {
        /* Best effort. */
      }
    },
    async shutdown() {
      try {
        await provider.shutdown();
      } catch {
        /* Best effort. */
      }
    },
  };
}

function isHttpError(error: unknown): error is { status: number; message?: unknown } {
  return typeof error === 'object' && error !== null && typeof (error as { status?: unknown }).status === 'number';
}

type ErrorTelemetry = ReturnType<typeof createErrorTelemetry>;

// Only discard stacks whose every recognizable frame is code we did not ship.
// V8 uses "at fn (url)"; Firefox and Safari use "fn@url".
//
// Two kinds of location are foreign. An extension's own files. And any http(s) location
// outside /_app/: everything we ship to the window is a module there (see foreignParseError
// for the one inline script, which every e2e run executes). A script a visitor's extension or
// in-app browser INJECTS into the page has no file of its own, so its frames carry the page's
// URL — "global code@https://freehire.me/jobs/<slug>:1:16" for a wallet probing
// window.ethereum, or a recursion at line 236 of a 134-line document. Those two families
// filled the client stream with ~70 events a day and were read as a release regression.
const EXTENSION_FRAME = /^(?:chrome|moz|safari|safari-web|edge)-extension:\/\//i;
const NOT_SHIPPED_FRAME = /^https?:\/\/[^/]+\/(?!_app\/)/i;
//
// One stack holding our frames is foreign too: the one an extension's code threw from. An
// extension that wraps a DOM method (Node.prototype.appendChild) sits on top of every call our
// hydration makes, and on a page whose DOM it already rewrote the wrapped call throws a
// HierarchyRequestError there, once per page view of that one visitor; dozens of those in a
// few minutes from a single browser read as a release-wide client error burst. When OUR frame
// is innermost the stack still reports, whatever extension frames sit below it.
// Only the DOM-mutation failures a wrapper throws: any other error with an extension frame on
// top may be ours passing through a wrapper that delegates to the native method, so it reports.
const DOM_WRAPPER_ERROR = /^(?:HierarchyRequest|NotFound)Error$/;
// Also used by the web client's handleError: an error thrown while hydrating or rendering
// never reaches the window listeners, SvelteKit catches it and hands it to handleError.
export function fromForeignCodeOnly(error: unknown): boolean {
  if (!(error instanceof Error) || typeof error.stack !== 'string') return false;
  const locations = error.stack
    .split('\n')
    .filter((line) => /^\s*at\s+|@\S+:\d+/.test(line))
    .map((line) =>
      line
        .trim()
        .replace(/^at\s+(?:.*?\s+\()?/, '')
        .replace(/^.*?@/, ''),
    );
  const [innermost] = locations;
  if (innermost === undefined) return false;
  if (EXTENSION_FRAME.test(innermost) && DOM_WRAPPER_ERROR.test(error.name)) return true;
  return locations.every((location) => EXTENSION_FRAME.test(location) || NOT_SHIPPED_FRAME.test(location));
}

// A parse error reaches the window listener with no frames at all, so the stack cannot
// say whose code it was; the event's filename can. Everything we ship is a module under
// /_app/ (and a chunk that fails to parse rejects its import() rather than firing here),
// so a SyntaxError from any other script is code a visitor's tooling injected: an
// automated browser evaluating a truncated script once per page view filled the client
// error stream with "Unexpected end of input" and nothing to act on. The static inline
// scripts in app.html are the one exception, and they run on every page, so a broken one
// fails every visit in the e2e run long before it could hide here.
function foreignParseError(error: unknown, filename: string): boolean {
  return error instanceof Error && error.name === 'SyntaxError' && !filename.includes('/_app/');
}

/** A provenance predicate is required in content scripts sharing a host page. */
export function installErrorListeners(
  target: EventTarget,
  telemetry: Pick<NonNullable<ErrorTelemetry>, 'capture'> | undefined,
  owns?: (error: Error, filename: string) => boolean,
) {
  // The foreign-code filter serves the caller with no predicate of its own (the web
  // client, where every window event is adopted by default). A caller that passes `owns`
  // already answers provenance — for a browser extension the extension's own frames ARE
  // its code — so its answer stands alone.
  const foreign = owns ? undefined : fromForeignCodeOnly;
  target.addEventListener('error', (event) => {
    const failure = event as ErrorEvent;
    if (failure.error == null) return;
    if (foreign?.(failure.error)) return;
    if (!owns && foreignParseError(failure.error, failure.filename || '')) return;
    if (!owns || (failure.error instanceof Error && owns(failure.error, failure.filename || '')))
      telemetry?.capture(failure.error);
  });
  target.addEventListener('unhandledrejection', (event) => {
    const reason: unknown = (event as PromiseRejectionEvent).reason;
    if (foreign?.(reason)) return;
    if (!owns || (reason instanceof Error && owns(reason, ''))) telemetry?.capture(reason);
  });
}
