// A translation of a part's English messages: the same keys, a string where
// English has a string and { one, other } where English has a plural. An
// object literal checked with `satisfies Shape<typeof en>` refuses a missing
// or extra key at `tsc` time.
export type Shape<T> = { [K in keyof T]: T[K] extends string ? string : { one: string; other: string } };
