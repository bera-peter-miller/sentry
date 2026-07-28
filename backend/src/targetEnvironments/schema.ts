/**
 * Hand-written request validation for the target-environments routes.
 *
 * Deliberately not a heavyweight schema library — this project's ethos is
 * minimal dependencies, and the shape being validated is small and stable.
 */

/** The subset of `TargetEnvironment` a client supplies when creating one. */
export interface CreateTargetEnvironmentBody {
  baseUrl: string;
  authMaterial: string;
  serviceName: string;
  versionEndpoint?: string;
}

export type CreateTargetEnvironmentValidation =
  | { valid: true; body: CreateTargetEnvironmentBody }
  | { valid: false; errors: string[] };

/**
 * Validates an unknown request body against the shape required to create a
 * target environment. Returns either the narrowed body or a list of
 * human-readable error messages (one per problem found).
 */
export function validateCreateTargetEnvironmentBody(
  input: unknown,
): CreateTargetEnvironmentValidation {
  const errors: string[] = [];

  if (typeof input !== 'object' || input === null) {
    return { valid: false, errors: ['request body must be a JSON object'] };
  }

  const body = input as Record<string, unknown>;

  if (typeof body.baseUrl !== 'string' || body.baseUrl.length === 0) {
    errors.push('baseUrl is required and must be a non-empty string');
  }

  if (typeof body.authMaterial !== 'string' || body.authMaterial.length === 0) {
    errors.push('authMaterial is required and must be a non-empty string');
  }

  if (typeof body.serviceName !== 'string' || body.serviceName.length === 0) {
    errors.push('serviceName is required and must be a non-empty string');
  }

  if (body.versionEndpoint !== undefined && typeof body.versionEndpoint !== 'string') {
    errors.push('versionEndpoint must be a string when present');
  }

  if (errors.length > 0) {
    return { valid: false, errors };
  }

  return {
    valid: true,
    body: {
      baseUrl: body.baseUrl as string,
      authMaterial: body.authMaterial as string,
      serviceName: body.serviceName as string,
      versionEndpoint: body.versionEndpoint as string | undefined,
    },
  };
}
