import {handleOAuth, secretMatches} from './auth.js';
export {Notebook} from './notebook.js';

const browserSyncMethods = new Map([
  ['/v1/notes', 'GET, HEAD'], ['/v1/note', 'GET, PUT, DELETE'], ['/v1/rename', 'POST'],
]);

function noStore(response, syncMethods) {
  const result = new Response(response.body, response);
  result.headers.set('Cache-Control', 'no-store');
  if (syncMethods) {
    result.headers.set('Access-Control-Allow-Origin', '*');
    result.headers.set('Access-Control-Expose-Headers', 'ETag');
  }
  return result;
}

export default {
  async fetch(request, env, ctx) {
    const url = new URL(request.url);
    if (!env.MU_PUBLIC_URL) return new Response('Configure MU_PUBLIC_URL', {status: 503});
    const origin = new URL(env.MU_PUBLIC_URL).origin;
    if (url.origin !== origin) return new Response('Invalid origin', {status: 403});
    const methods = browserSyncMethods.get(url.pathname);
    if (!methods && (url.pathname === '/mcp' || url.pathname.startsWith('/v1/'))) {
      const from = request.headers.get('Origin');
      if (from && from !== origin) return new Response('Invalid origin', {status: 403});
    }
    if (url.pathname.startsWith('/v1/')) {
      if (methods && request.method === 'OPTIONS' && request.headers.get('Origin') && request.headers.get('Access-Control-Request-Method')) {
        return noStore(new Response(null, {status: 204, headers: {
          'Access-Control-Allow-Methods': methods,
          'Access-Control-Allow-Headers': 'Authorization, Content-Type, If-Match, If-None-Match, Mu-Workspace',
        }}), methods);
      }
      const authorization = request.headers.get('Authorization') || '';
      if (!authorization.startsWith('Bearer ') || !await secretMatches(authorization.slice(7), env.MU_SYNC_TOKEN)) {
        return noStore(new Response('Unauthorized', {
          status: 401, headers: {'WWW-Authenticate': 'Bearer realm="Mu sync"'},
        }), methods);
      }
      const stub = env.NOTEBOOKS.getByName('default');
      return noStore(await stub.fetch(request), methods);
    }
    return noStore(await handleOAuth(request, env, ctx, origin));
  },
};
