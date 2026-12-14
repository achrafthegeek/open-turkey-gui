// Tipos mínimos do runtime do Wails (servido em /wails/runtime.js pelo app).
export declare const Call: {
  ByName(method: string, ...args: unknown[]): Promise<any>;
};
export declare const Events: {
  On(name: string, cb: (ev: { name: string; data: any }) => void): () => void;
};
