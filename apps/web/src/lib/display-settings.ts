// Protected display settings DTO (S3 Feat 6). Shared by the Host page and form.
export type DisplaySettings = { enabled: boolean; slug: string | null; version: number };

export function parseDisplaySettings(value: unknown): DisplaySettings {
  if (typeof value !== 'object' || value === null) throw new Error('Unexpected settings response');
  const v = value as Record<string, unknown>;
  if (typeof v.enabled !== 'boolean' || !(v.slug === null || typeof v.slug === 'string') || !Number.isSafeInteger(v.version) || (v.version as number) < 0) {
    throw new Error('Unexpected settings response');
  }
  return { enabled: v.enabled, slug: v.slug as string | null, version: v.version as number };
}
