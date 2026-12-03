// Mock switch. Public build-time environment variable (NEXT_PUBLIC_ prefix exposes it to the browser).
// Set NEXT_PUBLIC_MOCK=1 on Vercel to run the entire site in mock mode without a backend.
export const MOCK = process.env.NEXT_PUBLIC_MOCK === "1";
