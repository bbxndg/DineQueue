import { apiOrigin } from './config/api-origin.mjs';

const backendOrigin = apiOrigin(process.env.API_INTERNAL_URL);

const nextConfig = {
  poweredByHeader: false,
  async rewrites() {
    return [
      { source: '/api/health/live', destination: `${backendOrigin}/health/live` },
      { source: '/api/health/ready', destination: `${backendOrigin}/health/ready` },
      { source: '/api/v1/auth/login', destination: `${backendOrigin}/api/v1/auth/login` },
      { source: '/api/v1/auth/me', destination: `${backendOrigin}/api/v1/auth/me` },
      { source: '/api/v1/auth/logout', destination: `${backendOrigin}/api/v1/auth/logout` },
      { source: '/api/v1/queues', destination: `${backendOrigin}/api/v1/queues` },
      { source: '/api/v1/queues/:queueId/entries', destination: `${backendOrigin}/api/v1/queues/:queueId/entries` },
      { source: '/api/v1/me/queue-entries/active', destination: `${backendOrigin}/api/v1/me/queue-entries/active` },
      { source: '/api/v1/me/queue-entries/history', destination: `${backendOrigin}/api/v1/me/queue-entries/history` },
      { source: '/api/v1/me/queue-entries/:entryId/readiness', destination: `${backendOrigin}/api/v1/me/queue-entries/:entryId/readiness` },
      { source: '/api/v1/me/queue-entries/:entryId/cancel', destination: `${backendOrigin}/api/v1/me/queue-entries/:entryId/cancel` },
      { source: '/api/v1/me/queue-entries/:entryId', destination: `${backendOrigin}/api/v1/me/queue-entries/:entryId` },
      { source: '/api/v1/host/queues', destination: `${backendOrigin}/api/v1/host/queues` },
      { source: '/api/v1/host/queues/:queueId/history', destination: `${backendOrigin}/api/v1/host/queues/:queueId/history` },
      { source: '/api/v1/host/queues/:queueId/operations-report', destination: `${backendOrigin}/api/v1/host/queues/:queueId/operations-report` },
      { source: '/api/v1/host/queues/:queueId/matching', destination: `${backendOrigin}/api/v1/host/queues/:queueId/matching` },
      { source: '/api/v1/host/queues/:queueId/floor', destination: `${backendOrigin}/api/v1/host/queues/:queueId/floor` },
      { source: '/api/v1/host/queues/:queueId/entries', destination: `${backendOrigin}/api/v1/host/queues/:queueId/entries` },
      { source: '/api/v1/host/queues/:queueId/current', destination: `${backendOrigin}/api/v1/host/queues/:queueId/current` },
      { source: '/api/v1/host/queues/:queueId/match-and-call', destination: `${backendOrigin}/api/v1/host/queues/:queueId/match-and-call` },
      { source: '/api/v1/host/queues/:queueId/seating-assignments/:assignmentId/seat', destination: `${backendOrigin}/api/v1/host/queues/:queueId/seating-assignments/:assignmentId/seat` },
      { source: '/api/v1/host/queues/:queueId/seating-assignments/:assignmentId/checkout', destination: `${backendOrigin}/api/v1/host/queues/:queueId/seating-assignments/:assignmentId/checkout` },
      { source: '/api/v1/host/queues/:queueId/seating-assignments/:assignmentId/start-cleaning', destination: `${backendOrigin}/api/v1/host/queues/:queueId/seating-assignments/:assignmentId/start-cleaning` },
      { source: '/api/v1/host/queues/:queueId/seating-assignments/:assignmentId/finish-cleaning', destination: `${backendOrigin}/api/v1/host/queues/:queueId/seating-assignments/:assignmentId/finish-cleaning` },
      { source: '/api/v1/host/queues/:queueId/display-settings', destination: `${backendOrigin}/api/v1/host/queues/:queueId/display-settings` },
      { source: '/api/v1/public/displays/:slug/now-serving', destination: `${backendOrigin}/api/v1/public/displays/:slug/now-serving` },
      { source: '/api/v1/host/queues/:queueId/expire-holds', destination: `${backendOrigin}/api/v1/host/queues/:queueId/expire-holds` },
      { source: '/api/v1/host/queues/:queueId/call-next', destination: `${backendOrigin}/api/v1/host/queues/:queueId/call-next` },
      { source: '/api/v1/host/queues/:queueId/entries/:entryId/complete', destination: `${backendOrigin}/api/v1/host/queues/:queueId/entries/:entryId/complete` },
      { source: '/api/v1/host/queues/:queueId/entries/:entryId/cancel', destination: `${backendOrigin}/api/v1/host/queues/:queueId/entries/:entryId/cancel` },
      { source: '/api/v1/host/queues/:queueId/entries/:entryId/no-show', destination: `${backendOrigin}/api/v1/host/queues/:queueId/entries/:entryId/no-show` },
      { source: '/api/v1/host/queues/:queueId/enable-seating', destination: `${backendOrigin}/api/v1/host/queues/:queueId/enable-seating` },
      { source: '/api/v1/host/restaurants', destination: `${backendOrigin}/api/v1/host/restaurants` },
      { source: '/api/v1/host/restaurants/:restaurantId/floor-configuration', destination: `${backendOrigin}/api/v1/host/restaurants/:restaurantId/floor-configuration` },
    ];
  },
  async headers() {
    return [{ source: '/:path*', headers: [
      { key: 'X-Content-Type-Options', value: 'nosniff' },
      { key: 'X-Frame-Options', value: 'DENY' },
      { key: 'Referrer-Policy', value: 'same-origin' },
    ] }];
  },
};

export default nextConfig;
