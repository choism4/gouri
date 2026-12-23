export function getVersion(): Promise<string>;

export function getName(): Promise<string>;

export function getTauriVersion(): Promise<string>;

export function getIdentifier(): Promise<string>;

export function getBundleType(): Promise<string | null>;

export function supportsMultipleWindows(): Promise<boolean>;
