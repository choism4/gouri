export interface Proxy {
  all?: string | ProxyConfig;
  http?: string | ProxyConfig;
  https?: string | ProxyConfig;
}

export interface ProxyConfig {
  url: string;
  basicAuth?: {
    username: string;
    password: string;
  };
  noProxy?: string;
}

export interface ClientOptions {
  maxRedirections?: number;
  connectTimeout?: number;
  proxy?: Proxy;
  danger?: DangerousSettings;
}

export interface DangerousSettings {
  acceptInvalidCerts?: boolean;
  acceptInvalidHostnames?: boolean;
}

export function fetch(input: URL | Request | string, init?: RequestInit & ClientOptions): Promise<Response>;
