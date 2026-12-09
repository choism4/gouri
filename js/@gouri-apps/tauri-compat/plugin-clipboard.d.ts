export function writeText(text: string): Promise<void>;

export function readText(): Promise<string>;

export function writeHtml(html: string, altText?: string): Promise<void>;

export function clear(): Promise<void>;

export function writeSecret(text: string): Promise<void>;
