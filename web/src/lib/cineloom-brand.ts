export const CANVAS_ASSISTANT_NAME = "cineloom agent";

export const CINELOOM_NAME = "CineLoom";

// Translate host branding in UI copy only; keep command examples, package IDs,
// legacy filenames, paths, links and protocol identifiers usable as written.
const hostBrandOrLiteral = /`+[^`\n]*`+|(?:[a-z][\w+.-]*:\/\/|www\.)[^\s<>()，；。]+|BeeFTV(?![\w/@-]|\.[\w])/gi;

export function cineloomDisplayText(text: string): string {
    return text.replace(hostBrandOrLiteral, (token, offset: number) =>
        /^beeftv$/i.test(token) && !/[\w/@.-]/.test(text.charAt(offset - 1)) ? CINELOOM_NAME : token,);
}
