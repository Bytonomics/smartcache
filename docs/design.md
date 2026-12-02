---
type: Explanation
title: "smartcache: Design"
---

# Design

This page records the design of smartcache.
It lists the scenarios and rules the library keeps, its ports and seams, and the checks that back them.
Every term follows [GLOSSARY.md](../GLOSSARY.md).

## Scope

smartcache is a library, so the design uses library mode.
The glossary freezes the public vocabulary of one context, `SmartCache`, of type core.
The skill concepts that apply are ports, adapters, seams and collaborators.
The concepts that do not apply are listed under [Not applicable](#not-applicable).

## Project conventions

| Topic | Existing example | Rule followed |
|---|---|---|
| Option style | `ManagerOption` in `manager.go` | Functional options. An option returns an error for an unusable argument. |
| Error style | `errors.go` | One sentinel per case. Wrap with `%w`. Callers test with `errors.Is`. |
| Failure tagging | `cacheFailure` in `cachelayer.go` | Every Cache failure wraps `ErrCacheFailed`. `resolve` in `report.go` decides what a method returns. |
| Callback calls | `callbacks.go` | Only this file calls a Callback. `TestLayers_CallbacksOnlyInCallbacksFile` guards it. |
| Store calls | `cachelayer.go` | Only this file touches the Store, the Codec and the key building. |
| Fakes | `failSetStore` and `gatedStore` in `helpers_test.go` and `singleflight_contract_test.go` | Hand-written in-memory fakes. No mocking tool. |
| Test style | `tests := []struct{...}` with `t.Run` | Table-driven. Names carry a scenario or rule ID. |
| Checks | `Makefile`, `.golangci.yml`, `.pre-commit-config.yaml` | `make build-check`, `make fmt-check`, `make lint`, `make unit-test-coverage`. |
| Layout | root package, `memstore/`, `redisstore/`, `internal/keyspace/` | The root package is the core. The two store packages are adapters. |

The language is Go. The checks run through the `Makefile` targets above.

## Scenarios

| ID | Given, when, then |
|---|---|
| S1 | A read through misses. The Loader runs, the result is cached, the Outcome is `Loaded`. |
| S2 | A read through hits. The value comes from an Entry with no Loader call. The Outcome is `Hit`. |
| S3 | A row is missing. The Loader returns `ErrNotFound` and the read returns it. With Negative TTL above zero, the next read returns `NegativeHit` without a Loader call. |
| S4 | Concurrent reads miss one Key. One Loader call runs and the others share its result. |
| S5 | A Put runs the Writer first, then caches what it returned. A Writer error is returned unchanged and nothing is cached. |
| S6 | A Delete runs the Deleter first, then evicts the Entries. A Deleter error leaves the Entry. |
| S7 | A Cache failure follows a successful Callback. The valid value comes back with an error matching `ErrCacheFailed`. When Tolerate cache failures is set, the Cache failure handler receives the failure and the call returns nil. |
| S8 | An Alias read finds the record by Alias. A Cache not registered as an alias group returns `ErrNotAliasGroup`. |
| S9 | A Key prefix eviction removes every Entry under the Key prefix. An empty or wildcard Key prefix is rejected. A Store without the ability returns `ErrPrefixEvictNotSupported`. |
| S10 | Register rejects a duplicate cache name, a TTL of zero or less without Allow infinite, an empty Namespace and a pointer entity type. |
| S11 | A nil Callback returns `ErrNilCallback`. A Callback that returns `(nil, nil)` gets `ErrNilValue`. Nothing is cached. |
| S12 | With `WithOTLP` the Cache records Metrics and Shutdown flushes them. Without it, recording does nothing. |

## Rules

| ID | Rule |
|---|---|
| R1 | A Through operation runs its Callback before any change to the Cache. A Callback error is returned alone, unchanged, and never matches `ErrCacheFailed`. |
| R2 | A Cache failure after a successful Callback returns the valid value with an error matching `ErrCacheFailed`. When Tolerate cache failures is set, it returns nil instead. The Outcome is the same either way. |
| R3 | A Cache never stores nil. A Callback that returns `(nil, nil)` gets `ErrNilValue` and nothing is cached. |
| R4 | A nil Callback returns `ErrNilCallback` before any work. |
| R5 | A TTL is positive unless Allow infinite is set. Jitter only shortens it, to within `[(1-fraction)*TTL, TTL]`, with the fraction in `[0, 1)`. |
| R6 | A missing row is cached only as a Negative marker, only when Negative TTL is above zero, and only by Read through and Read many through. Any other Loader error is never cached. |
| R7 | Concurrent reads that miss one Key on one Cache run one Loader, unless Singleflight is disabled. Singleflight never applies to a Writer, a Deleter or Read many through. |
| R8 | A cache name is non-empty and unique on its Manager. A Namespace is non-empty. A failed Register does not use up the name. |
| R9 | A Cached entity type is never a pointer type. Register panics with `ErrPointerType`. |
| R10 | An Alias method works only on a Cache registered as an alias group, else `ErrNotAliasGroup`. Registering one needs a Store with the alias ability and a UniqueKeyed entity. |
| R11 | A Key prefix is literal. It is non-empty and has no `*`. A Store without the ability returns `ErrPrefixEvictNotSupported`. |
| R12 | A Store never sees the Cached entity. The Codec owns encoding and decoding. |
| R13 | Tolerate cache failures hides only Cache failures, and each one goes to the Cache failure handler. Callback errors and Argument errors are returned either way. |
| R14 | The library never logs. |
| R15 | A value-derived operation needs a UniqueKeyed entity with a non-empty Unique key, else `ErrNotUniqueKeyed`. |
| R16 | A Cache times Loader and Load-missing calls with its Manager's Clock. |
| R17 | A Cache draws Jitter from its Manager's RandomSource. |
| R18 | A Store that keeps its own expiry expires Entries by its Clock. `memstore` takes one. |
| R19 | An Alias has a non-empty field and a non-empty value. Every alias method of a Cache and of a Store's `AliasOps` rejects an empty Alias with `ErrEmptyAlias` before any Callback or Store work. |
| R20 | A Manager that tolerates Cache failures reports the Cache failure of a call to its Cache failure handler exactly once, naming the first failed Cache operation. A Callback error and an Argument error never reach the handler. The handler is required, and a nil handler is rejected with `ErrNilCacheFailureHandler`. |

## Classification

| Term | Class |
|---|---|
| Manager, Cache, Store, Codec | Plain terms. They hold configuration and state, but no business rule. |
| Alias | Value object. `AliasRef` has two string fields and no pointer-receiver method. Neither field is empty. |
| Outcome | Value object. A defined integer type with named constants. |
| CacheFailure, CacheOperation | Value objects. `CacheFailure` is a plain struct. `CacheOperation` is a defined string type with named constants. |
| Jitter | Pure function `applyJitter` in `jitter.go`. It takes the RandomSource as a parameter. |
| Read through, Put, Set, Delete, Evict | Use cases. Each is a method on `Cache[T]`. |

## Ports, adapters and seams

A collaborator is anything a test would replace, or anything that touches the outside world or varies between runs.
The Manager is the composition point of the library.
A Caller builds the Manager and hands it the Store and the options.

| Collaborator | Interface | Production adapter | Test fake |
|---|---|---|---|
| Store | `CacheStore` in `store.go` | `memstore.New`, `redisstore.New` | `failSetStore`, `failDeleteStore`, `gatedStore`, `valueRecordingStore` |
| Batch reads | `BatchCacheStore` | `redisstore` | `memstore` falls back per Key |
| Prefix eviction | `PrefixCacheStore` | `memstore`, `redisstore` | `memstore` |
| Alias groups | `AliasCacheStore`, `AliasOps`, `PrefixAliasOps` in `alias.go` | `memstore`, `redisstore` Colocated and Sharded | `memstore` |
| Codec | `Codec` in `store.go` | `jsonCodec` | custom codec in `codec_contract_test.go` |
| Clock | `Clock` in `clock.go` | `SystemClock`, the default of the Manager and of `memstore` | `steppingClock`, `manualClock` |
| Random source | `RandomSource` in `clock.go` | `cryptoRandom`, the default of the Manager. It draws from `crypto/rand`. | `randomFunc` |
| Cache failure handler | `CacheFailureHandler` in `cachefailure.go` | None. The Caller supplies it, and `WithTolerateCacheFailures` requires it. | Recording closures in `cachefailure_test.go` |
| Metrics export | `OTLPConfig`, `OTLPOption` in `telemetry.go` | the OTLP gRPC exporter | `WithMeterProviderForTest` with a manual reader |

The root package imports no store package.
Each store package imports the root package.
`internal/keyspace` builds the Storage keys.

## Not applicable

- **Aggregate.** The library holds no business state and saves nothing. A Cache holds a handle to a Store, not a set of rules that must stay consistent.
- **Domain event and outbox.** The library raises no events. An Outcome is returned to the Caller and never published.
- **Persistence mapping and placement table.** The library keeps no system of record and no search index.
- **Seam table per use case.** A use case here is a method on `Cache[T]`, and the collaborators belong to the Manager.

## Test map

| ID | Tests |
|---|---|
| S1 | `TestS1_Get_ReadThrough_MissThenHit` |
| S2 | `TestS2_Set_ThenHit` |
| S3 | `TestS3_NegativeCaching_Enabled` |
| S4 | `TestS4_Singleflight_ConcurrentColdReadsShareOneLoad` |
| S5 | `TestS5_Put_WriterSuccess_ThenHit`, `TestS5_Put_WriterError_PropagatedNotCached` |
| S6 | `TestS6_DeleteByKey_PlainCache`, `TestS6_DeleteManyByKey` |
| S7 | `TestS7_GetByKey_CacheFailureContract`, `TestS7_PutByKey_CacheFailureContract`, `TestS7_Delete_CacheFailureContract` |
| S8 | `TestS8_Alias_PutAndReadByPrimaryAndAlias`, `TestS8_GetByAlias_PlainCacheOutcomeIsHit` |
| S9 | `TestS9_EvictByKeyPrefix_Plain_RemovesOnlyMatchingKeys`, `TestS9_EvictByKeyPrefix_Alias_RemovesOnlyMatchingRecords`, `TestS9_DeleteByKeyPrefix_PlainCache` |
| S10 | `TestS10_Register_DuplicateName_Error`, `TestS10_Register_TTLValidation` |
| S11 | `TestS11_NilCallback_ReturnsErrNilCallback`, `TestS11_GetByKey_LoaderReturnsNilValue_ErrNilValue` |
| S12 | `TestS12_Manager_Shutdown_NoOTLP_NoOp`, `TestS12_NoOTLP_RecordsNothing`, `TestS12_WithOTLP_Headers_SentAsMetadata`, `TestS12_WithOTLP_ResourceAttributes_SentOnResource` |
| R1 | `TestR1_CacheFailure_PropertyCallbackErrorIsNeverWrapped` |
| R2 | `TestR2_TolerateCacheFailures_ManagerOption`, `TestR2_Put_PopulateFailure_NonFatal` |
| R3 | `TestR3_Put_WriterNilValue_ErrNilValue`, `TestR3_SetByKey_NilValue_RejectedBeforeCodec`, `TestR3_GetManyByKey_LoadedNilValue` |
| R4 | `TestR4_Delete_NilDeleter_ReturnsErrNilCallback`, `TestR4_DeleteByAlias_PlainCache_RejectsBeforeDeleting` |
| R5 | `TestR5_Jitter_DownwardWithinBounds`, `TestR5_TTLContract_JitterRules`, `TestR5_Register_InvalidJitterFraction` |
| R6 | `TestR6_NegativeCaching_Disabled`, `TestR6_GetByKey_TransientLoaderError_NotCached`, `TestR6_GetMany_NegativeCachesNotFound` |
| R7 | `TestR7_Singleflight_DedupsColdLoads`, `TestR7_Put_ConcurrentCalls_NotDeduped`, `TestR7_Singleflight_ScopeAndDisable` |
| R8 | `TestR8_Register_EmptyName_Error`, `TestR8_Register_EmptyNamespace_Error`, `TestR8_Register_FailedRegisterKeepsName` |
| R9 | `TestR9_Register_PanicsOnPointerType` |
| R10 | `TestR10_Alias_NotAliasGroup_Errors`, `TestR10_RegisterAliasGroup_PanicsWhenStoreNotAlias`, `TestR10_RegisterAliasGroup_PanicsWhenTNotUniqueKeyed` |
| R11 | `TestR11_EvictByKeyPrefix_EmptyPrefix_RejectsAndDeletesNothing`, `TestR11_EvictByKeyPrefix_WildcardPrefix_RejectsAndDeletesNothing`, `TestR11_EvictByKeyPrefix_UnsupportedStore_ReturnsErrPrefixEvictNotSupported`, `TestR11_GlobLiteral` |
| R12 | `TestR12_Store_HoldsOnlyCodecBytes` |
| R13 | `TestR13_TolerateCacheFailures_Matrix` |
| R14 | `TestR14_LibraryNeverLogs` |
| R15 | `TestR15_ValueDerivedMethods_PutAndEvict`, `TestR15_Delete_NotUniqueKeyed_RunsNoDeleter`, `TestR15_Delete_AliasGroup` |
| R16 | `TestR16_WithClock_NilIsRejected`, `TestR16_NewManager_ClockDefaultsToSystemClock`, `TestR16_CacheTimesCallbacksWithManagerClock` |
| R17 | `TestR17_WithRandomSource_NilIsRejected`, `TestR17_NewManager_RandomSourceDefault`, `TestR17_CacheDrawsJitterFromManagerRandomSource` |
| R18 | `TestR18_MemstoreExpiresEntriesByItsClock`, `TestR18_MemstoreDefaultClock_ExpiresByWallClock`, `TestR18_MemstoreWithClock_NilPanics`, `TestR18_SystemClock_ReadsWallClock` |
| R19 | `TestR19_EmptyAlias_IsRejected`, `TestR19_EmptyAlias_NotHiddenByTolerateCacheFailures`, `TestR19_AliasRef_Validate`, `TestR19_MemstoreAliasOps_EmptyAlias_IsRejected`, `TestR19_RedisstoreAliasOps_EmptyAlias_IsRejected` |
| R20 | `TestR20_WithTolerateCacheFailures_NilHandlerIsRejected`, `TestR20_TolerateCacheFailures_ReportsEachFailureOnce`, `TestR20_Handler_NotCalledFor`, `TestR20_NotTolerating_StillReturnsErrCacheFailed` |

Some scenarios are proved in part by a rule test.
The rejection clauses of S9 are proved by the R11 tests.
The empty-Namespace clause of S10 is proved by `TestR8_Register_EmptyNamespace_Error`.
The pointer clause of S10 is proved by `TestR9_Register_PanicsOnPointerType`.

## Checklist

| # | Check | Result | Evidence |
|---|---|---|---|
| C1 | The core imports no adapter, driver or framework. | Finding | The root package imports no store package. `telemetry.go` and `manager.go` import OpenTelemetry and gRPC, because metrics export is a feature of the library. |
| C2 | No collaborator is built outside the composition root. | Finding | `NewManager` builds `SystemClock` and `cryptoRandom`. `Register` builds `jsonCodec`. `NewManager` builds the OTLP exporter. They are defaults of the Manager, which is the composition point. |
| C3 | No global collaborator instance, no `init`. | Pass | Package variables are sentinel errors, the Negative marker bytes and embedded Lua scripts. No `func init` exists. |
| C4 | No clock, random or environment call in the core. | Pass | `time.Now` and `crypto/rand` appear only in the adapters in `clock.go`. |
| C5 | Every scenario and rule has a named test. | Pass | See the test map. |
| C6 | Every interface has a fake and a contract test over fake and adapter. | Finding | Fakes exist for every interface. No suite runs one `CacheStore` contract over both `memstore` and `redisstore`. |
| C7 | No library relation crosses an aggregate. | Not applicable | The library has no aggregate and no persistence library. |
| C8 | The index entry matches the placement table. | Not applicable | The library keeps no index. |
| C9 | Nothing outside the type assigns its fields. | Pass | `Cache`, `Manager` and `store` fields are unexported. `EntityOptions`, `Options` and `AliasRef` are plain data. |
| C10 | Interfaces contain no technology words. | Finding | `store.go` names Redis and `MGET` in comments. `AliasMode` in `alias.go` describes Redis Cluster slots. |
| C11 | No `_Avoid_` word appears in an identifier. | Finding | The unexported method `fullKey` in `cache.go` and the local `fk` in `cachelayer.go` use the avoided term "full key" for a Storage key. The other hit is test data `{ns}` in `redisstore/prefix_test.go`, which is not an identifier. |
| C12 | No bare primitive for an identifier or status. | Finding | A Key and a Namespace are plain strings that the Caller chooses. `Outcome` and `AliasMode` are defined types. |
| C13 | Value objects cannot change after creation. | Pass | No pointer-receiver method exists on `AliasRef` or `Outcome`. |
| C14 | Events are built only inside their aggregate. | Not applicable | The library has no events. |
| C15 | Interface files import only core types. | Pass | `store.go`, `alias.go` and `clock.go` import `context`, `time` and the standard library only. |
| C16 | Adapters translate driver errors. | Pass | `redisstore` maps a refused `SCAN` to `ErrPrefixEvictNotSupported`. `cacheFailure` wraps every other Store failure in `ErrCacheFailed`. |
| C17 | Fakes are in-memory. No mock of an interface. | Pass | The tests use hand-written fakes. The search for `gomock`, `testify/mock` and `mockery` finds none. |
| C18 | A use case rejects the zero value of a value-object input. | Pass | `AliasRef.Validate` in `alias.go` rejects an empty field or value in all five alias methods of the Cache and in `GetByAlias`, `SetByAlias` and `EvictByAlias` of `memstore` and both `redisstore` modes. `TestR19_EmptyAlias_IsRejected` covers 15 rows. |
| C19 | Every identifier kind and closed set has a defined type. | Pass | `Outcome` and `AliasMode` are defined types with named constants. The search for `type X = Y` finds none. |
| C20 | A function with two parameters of one type takes named fields. | Finding | The unexported helper `nilCallbackError(method, arg string)` takes two strings. |

## Follow-ups

- **C1.** Move the metrics export into its own package if the root package must stay free of OpenTelemetry. This is a larger API change.
- **C6.** Add one `CacheStore` contract suite and run it over `memstore` and `redisstore`.
- **C10.** Describe the Alias modes without Redis Cluster words.
- **C11.** Rename `fullKey` to `storageKey` in `cache.go`, and its callers in `cachelayer.go`.
- **Tests.** The tests were compiled, vetted and linted. They were not run during this change.

## Related

- [GLOSSARY.md](../GLOSSARY.md)
- [concepts.md](concepts.md)
- [reference.md](reference.md)
- [stores.md](stores.md)
- [error-handling.md](error-handling.md)
