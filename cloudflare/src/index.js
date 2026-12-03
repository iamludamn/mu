import {handleOAuth, secretMatches} from './auth.js';
export {Notebook} from './notebook.js';

function noStore(response) {
  const result = new Response(response.body, response);
  result.headers.set('Cache-Control', 'no-store');
  return result;
}

export default {
  async fetch(request, env, ctx) {
    const url = new URL(request.url);
    if (!env.MU_PUBLIC_URL) return new Response('Configure MU_PUBLIC_URL', {status: 503});
    const origin = new URL(env.MU_PUBLIC_URL).origin;
    if (url.origin !== origin) return new Response('Invalid origin', {status: 403});
    if (url.pathname === '/mcp' || url.pathname.startsWith('/v1/')) {
      const from = request.headers.get('Origin');
      if (from && from !== origin) return new Response('Invalid origin', {status: 403});
    }
    if (url.pathname.startsWith('/v1/')) {
      const authorization = request.headers.get('Authorization') || '';
      if (!authorization.startsWith('Bearer ') || !await secretMatches(authorization.slice(7), env.MU_SYNC_TOKEN)) {
        return new Response('Unauthorized', {
          status: 401, headers: {'WWW-Authenticate': 'Bearer realm="Mu sync"', 'Cache-Control': 'no-store'},
        });
      }
      const stub = env.NOTEBOOKS.getByName('default');
      return noStore(await stub.fetch(request));
    }
    return noStore(await handleOAuth(request, env, ctx, origin));
  },
};
