// Minimal types for the Wails runtime (served at /wails/runtime.js by the app).
export declare const Call: {
  ByName(method: string, ...args: unknown[]): Promise<any>;
};
export declare const Events: {
  On(name: string, cb: (ev: { name: string; data: any }) => void): () => void;
};
