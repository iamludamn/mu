import {
  AuthorizationError, CimdFetchError, OAuthAuthorizationServer, OAuthResourceServer, insufficientScope,
} from '@cloudflare/workers-oauth-provider';
import { handleMcp } from './mcp.js';

const READ = 'notes:read';
const WRITE = 'notes:write';
const LEGACY = 'notes:legacy';
const scopes = [READ, WRITE, LEGACY, 'offline_access'];

const encode = new TextEncoder();
export async function secretMatches(value, expected) {
  if (!expected || typeof value !== 'string' || value.length > 4096) return false;
  const [presented, correct] = await Promise.all([value, expected].map(
    input => crypto.subtle.digest('SHA-256', encode.encode(input)),
  ));
  return crypto.subtle.timingSafeEqual(presented, correct);
}

function escapeHtml(text) {
  return text.replace(/[<>&"']/g, char => '&#' + char.charCodeAt(0) + ';');
}

function consentPage(client, handle) {
  const name = escapeHtml(client.clientName);
  return `<!doctype html><html lang="en"><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1"><title>Mu · Authorize ${name}</title>
<h1>Connect ${name} to Mu</h1>
<p>${client.clientDomain ? 'Publisher: ' + escapeHtml(client.clientDomain) : 'The client supplied this name.'}
Access returns to <strong>${escapeHtml(client.redirectHost)}</strong>.</p>
${client.redirectIsLoopback ? '<p>Continue only if you started this connection from an app on your computer.</p>' : ''}
<form method="post" action="/authorize">
<input type="hidden" name="handle" value="${escapeHtml(handle)}">
<p><label>Notebook owner key <input type="password" name="owner_key" autocomplete="current-password"></label></p>
<fieldset><legend>Allow access to this notebook</legend>
<p>Read and search notes</p>
<p><label><input type="checkbox" name="scope" value="notes:write"> Create and edit notes</label></p>
<p><label><input type="checkbox" name="scope" value="notes:legacy"> Also enable full replacement and deletion (requires edit access)</label></p>
${client.scope.includes('offline_access') ? '<p><label><input type="checkbox" name="scope" value="offline_access"> Keep access after this session</label></p>' : ''}
</fieldset>
<p><button name="decision" value="allow">Authorize client</button> <button name="decision" value="deny">Deny</button></p>
</form></html>`;
}

async function consent(request, env, issuer) {
  const api = issuer.getOAuthApi(env);
  try {
    if (request.method === 'GET') {
      const current = await api.parseAuthRequest(request);
      const client = await api.describeConsent(current);
      const page = await api.beginConsent(current);
      page.headers.set('Content-Type', 'text/html; charset=utf-8');
      page.headers.set('Cache-Control', 'no-store');
      page.headers.set('Referrer-Policy', 'no-referrer');
      return new Response(consentPage(client, page.handle), { headers: page.headers });
    }
    if (request.method !== 'POST') return new Response(null, {status: 405, headers: {Allow: 'GET, POST'}});
    if (request.headers.get('Origin') !== new URL(request.url).origin) return new Response('Invalid origin', {status: 403});
    const form = await request.formData();
    const handle = String(form.get('handle') || '');
    if (form.get('decision') === 'deny') {
      const denied = await api.denyConsent(request, handle);
      return new Response(null, {status: 303, headers: denied.headers});
    }
    if (form.get('decision') !== 'allow' || !await secretMatches(form.get('owner_key'), env.MU_OWNER_KEY)) {
      return new Response('Owner authentication required', {status: 403, headers: {'Cache-Control': 'no-store'}});
    }
    const selected = [READ, ...new Set(form.getAll('scope'))];
    if (selected.some(scope => !scopes.includes(scope)) || (selected.includes(LEGACY) && !selected.includes(WRITE))) {
      return new Response('Invalid scope selection', {status: 400});
    }
    const approved = await api.approveConsent(request, handle, {scope: selected});
    const grant = await api.completeAuthorization({
      request: approved.request, scope: approved.request.scope, userId: 'owner', metadata: {}, props: {},
    });
    approved.headers.set('Location', grant.redirectTo);
    return new Response(null, {status: 303, headers: approved.headers});
  } catch (error) {
    if (error instanceof AuthorizationError && error.redirectTo) return Response.redirect(error.redirectTo, 302);
    if (error instanceof AuthorizationError || error instanceof CimdFetchError) {
      return new Response('Invalid or expired authorization request', {status: 400});
    }
    throw error;
  }
}

export function handleOAuth(request, env, ctx, origin) {
  const resource = origin + '/mcp';
  const issuer = new OAuthAuthorizationServer({
    issuer: origin, resources: [resource], scopesSupported: scopes,
    clientRegistrationEndpoint: '/oauth/register', clientIdMetadataDocumentEnabled: true,
    tokenExchangeCallback({scope}) {
      return scope.includes('offline_access') ? undefined : {refreshTokenTTL: 0};
    },
  });
  const path = new URL(request.url).pathname;
  if (path === '/authorize') return consent(request, env, issuer);
  if (path === '/mcp' || path === '/.well-known/oauth-protected-resource/mcp') {
    const server = new OAuthResourceServer({
      resourceMetadata: {resource, authorization_servers: [origin]}, requiredScopes: [READ],
      validateToken: bindings => (audience, token) => issuer.validateToken(audience, token, bindings),
      handler: {
        fetch(req, bindings, context) {
          if (context.auth.userId !== 'owner' || !context.auth.scope.includes(READ)) {
            return insufficientScope(context.auth, [READ]);
          }
          return handleMcp(req, bindings.NOTEBOOKS.getByName('default'), context.auth.scope);
        },
      },
    });
    return server.fetch(request, env, ctx);
  }
  return issuer.fetch(request, env, ctx);
}
