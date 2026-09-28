/**
 * Cryptographic Utilities for Android Keystore Hardware Attestation & ECDSA P-256
 * Supports WebCrypto API natively for Cloudflare Workers.
 */

/**
 * Converts a Base64 string to Uint8Array (works in Workers and Node.js environments)
 */
export function base64ToUint8Array(base64: string): Uint8Array {
  const cleanBase64 = base64.replace(/\s+/g, '').replace(/-/g, '+').replace(/_/g, '/');
  const binaryString = atob(cleanBase64);
  const bytes = new Uint8Array(binaryString.length);
  for (let i = 0; i < binaryString.length; i++) {
    bytes[i] = binaryString.charCodeAt(i);
  }
  return bytes;
}

/**
 * Converts a Uint8Array to a Base64 string
 */
export function uint8ArrayToBase64(bytes: Uint8Array): string {
  let binary = '';
  for (let i = 0; i < bytes.byteLength; i++) {
    binary += String.fromCharCode(bytes[i]);
  }
  return btoa(binary);
}

/**
 * Imports an ECDSA P-256 Public Key into a WebCrypto CryptoKey.
 * Accepts:
 *  - Base64 encoded SPKI DER (Standard Android X509EncodedKeySpec export)
 *  - Raw 65-byte uncompressed EC Point (0x04 || X || Y)
 */
export async function importP256PublicKey(publicKeyInput: string | Uint8Array): Promise<CryptoKey> {
  const bytes = typeof publicKeyInput === 'string'
    ? base64ToUint8Array(publicKeyInput)
    : publicKeyInput;

  // Case 1: SPKI DER (Starts with ASN.1 sequence 0x30)
  if (bytes[0] === 0x30) {
    return await crypto.subtle.importKey(
      'spki',
      bytes,
      {
        name: 'ECDSA',
        namedCurve: 'P-256'
      },
      false,
      ['verify']
    );
  }

  // Case 2: Raw 65-byte uncompressed point (0x04 + 32-byte X + 32-byte Y)
  if (bytes.length === 65 && bytes[0] === 0x04) {
    const jwk: JsonWebKey = {
      kty: 'EC',
      crv: 'P-256',
      x: uint8ArrayToBase64(bytes.slice(1, 33)).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, ''),
      y: uint8ArrayToBase64(bytes.slice(33, 65)).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, ''),
      ext: false
    };

    return await crypto.subtle.importKey(
      'jwk',
      jwk,
      {
        name: 'ECDSA',
        namedCurve: 'P-256'
      },
      false,
      ['verify']
    );
  }

  throw new Error(`Unsupported public key format. Expected SPKI DER or 65-byte raw uncompressed point, got ${bytes.length} bytes.`);
}

/**
 * Converts ASN.1 DER signature (produced by Java Signature "SHA256withECDSA")
 * into IEEE P1363 raw 64-byte format (required by WebCrypto ECDSA).
 */
export function derToRawSignature(derSig: Uint8Array): Uint8Array {
  // If already 64 bytes, it is already IEEE P1363
  if (derSig.length === 64) {
    return derSig;
  }

  if (derSig[0] !== 0x30) {
    return derSig;
  }

  let offset = 2; // skip 0x30 and length
  if (derSig[1] & 0x80) {
    offset = 2 + (derSig[1] & 0x7f);
  }

  // Read r
  if (derSig[offset] !== 0x02) throw new Error('Malformed DER signature: expected integer tag 0x02 for r');
  offset++;
  const rLen = derSig[offset++];
  let rBytes = derSig.slice(offset, offset + rLen);
  offset += rLen;

  // Read s
  if (derSig[offset] !== 0x02) throw new Error('Malformed DER signature: expected integer tag 0x02 for s');
  offset++;
  const sLen = derSig[offset++];
  let sBytes = derSig.slice(offset, offset + sLen);

  // Strip leading zeros if present
  while (rBytes.length > 32 && rBytes[0] === 0x00) rBytes = rBytes.slice(1);
  while (sBytes.length > 32 && sBytes[0] === 0x00) sBytes = sBytes.slice(1);

  // Pad to 32 bytes each
  const raw = new Uint8Array(64);
  raw.set(rBytes, 32 - rBytes.length);
  raw.set(sBytes, 64 - sBytes.length);

  return raw;
}

/**
 * Verifies an ECDSA P-256 SHA-256 signature using WebCrypto.
 */
export async function verifyP256Signature(
  publicKey: CryptoKey,
  signatureBytes: Uint8Array,
  dataBytes: Uint8Array
): Promise<boolean> {
  try {
    const rawSig = derToRawSignature(signatureBytes);
    return await crypto.subtle.verify(
      {
        name: 'ECDSA',
        hash: 'SHA-256'
      },
      publicKey,
      rawSig,
      dataBytes
    );
  } catch (err) {
    console.error('P256 verification failed:', err);
    return false;
  }
}
