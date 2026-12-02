// Package keyspace builds every smartcache Redis key string, so the key layout has a single
// source of truth shared by the smartcache core and its backends. It deliberately has NO
// dependency on the smartcache package (which would be an import cycle); the slot-placement
// strategy is passed as a plain bool `sharded`.
package keyspace

import "strings"

const (
	globalPrefix = "bc"   // Bytonomics Cache — top-level namespace on every key
	grpSeg       = "grp"  // reverse alias-pointer segment
	membSeg      = "memb" // members-hash segment
)

// NonAliasKey builds a plain (non-alias) cache value key: bc::<namespace>::<key>.
func NonAliasKey(namespace, key string) string {
	return globalPrefix + "::" + namespace + "::" + key
}

// ValueKey builds the value key for one alias-group record.
// Colocated (sharded=false): bc::{namespace}::<pk>  — the whole entity shares one slot.
// Sharded   (sharded=true):  bc::{namespace::<pk>}     — one slot per record.
func ValueKey(namespace, pk string, sharded bool) string {
	if sharded {
		return globalPrefix + "::{" + namespace + "::" + pk + "}"
	}
	return globalPrefix + "::{" + namespace + "}::" + pk
}

// MembersKey builds the members-HASH key (field -> aliasValue) for one record.
// Colocated: bc::memb::{namespace}::<pk> ; Sharded: bc::memb::{namespace::<pk>}.
func MembersKey(namespace, pk string, sharded bool) string {
	if sharded {
		return globalPrefix + "::" + membSeg + "::{" + namespace + "::" + pk + "}"
	}
	return globalPrefix + "::" + membSeg + "::{" + namespace + "}::" + pk
}

// PointerKey builds a reverse alias pointer key (its value is the primary key).
// Colocated: bc::grp::{namespace}::<field>::<value> ; Sharded: bc::grp::{namespace::<field>::<value>}.
func PointerKey(namespace, field, value string, sharded bool) string {
	if sharded {
		return globalPrefix + "::" + grpSeg + "::{" + namespace + "::" + field + "::" + value + "}"
	}
	return globalPrefix + "::" + grpSeg + "::{" + namespace + "}::" + field + "::" + value
}

// The three Colocated-only prefixes let the single-slot Colocated Lua rebuild sibling keys
// (all under the same {namespace} tag): the value key from a pk, the members key from a pk, and a
// pointer key from a field+value. Sharded never needs these (its reverse pointer stores the pk
// directly and its record ops rebuild keys from that pk via ValueKey/MembersKey).

// ColocatedValuePrefix returns bc::{namespace}::  (value key = prefix + pk).
func ColocatedValuePrefix(namespace string) string {
	return globalPrefix + "::{" + namespace + "}::"
}

// ColocatedMembersPrefix returns bc::memb::{namespace}::  (members key = prefix + pk).
func ColocatedMembersPrefix(namespace string) string {
	return globalPrefix + "::" + membSeg + "::{" + namespace + "}::"
}

// ColocatedGrpPrefix returns bc::grp::{namespace}::  (pointer key = prefix + field + "::" + value).
func ColocatedGrpPrefix(namespace string) string {
	return globalPrefix + "::" + grpSeg + "::{" + namespace + "}::"
}

// Match describes a family of keys by a literal Prefix and a literal Suffix: a key is in the family
// when it has both. Neither field contains wildcards. Stores turn a Match into a backend pattern
// (redisstore: a glob; memstore: string comparison).
type Match struct {
	Prefix string
	Suffix string
}

// Contains reports whether key belongs to the family.
func (m Match) Contains(key string) bool {
	return len(key) >= len(m.Prefix)+len(m.Suffix) &&
		strings.HasPrefix(key, m.Prefix) && strings.HasSuffix(key, m.Suffix)
}

// NonAliasKeyPrefix is the literal storage prefix of every plain-cache key of namespace whose logical key
// starts with keyPrefix: bc::<namespace>::<keyPrefix>.
func NonAliasKeyPrefix(namespace, keyPrefix string) string {
	return globalPrefix + "::" + namespace + "::" + keyPrefix
}

// ValueMatch matches every alias-group value key of namespace whose primary key starts with pkPrefix.
// Colocated: {Prefix: "bc::{"+namespace+"}::"+pkPrefix, Suffix: ""}.
// Sharded:   {Prefix: "bc::{"+namespace+"::"+pkPrefix, Suffix: "}"}.
func ValueMatch(namespace, pkPrefix string, sharded bool) Match {
	if sharded {
		return Match{Prefix: globalPrefix + "::{" + namespace + "::" + pkPrefix, Suffix: "}"}
	}
	return Match{Prefix: globalPrefix + "::{" + namespace + "}::" + pkPrefix}
}

// MembersMatch matches every alias-group members-hash key of namespace whose primary key starts with pkPrefix.
// Colocated: {Prefix: "bc::memb::{"+namespace+"}::"+pkPrefix, Suffix: ""}.
// Sharded:   {Prefix: "bc::memb::{"+namespace+"::"+pkPrefix, Suffix: "}"}.
func MembersMatch(namespace, pkPrefix string, sharded bool) Match {
	if sharded {
		return Match{Prefix: globalPrefix + "::" + membSeg + "::{" + namespace + "::" + pkPrefix, Suffix: "}"}
	}
	return Match{Prefix: globalPrefix + "::" + membSeg + "::{" + namespace + "}::" + pkPrefix}
}

// PrimaryFromValueKey is the inverse of ValueKey: it returns the primary key inside a value key of
// namespace and true, or "" and false when key is not a value key of namespace for that mode.
func PrimaryFromValueKey(namespace, key string, sharded bool) (string, bool) {
	return primaryOf(ValueMatch(namespace, "", sharded), key)
}

// PrimaryFromMembersKey is the inverse of MembersKey: it returns the primary key inside a members
// key of namespace and true, or "" and false when key is not a members key of namespace for that mode.
func PrimaryFromMembersKey(namespace, key string, sharded bool) (string, bool) {
	return primaryOf(MembersMatch(namespace, "", sharded), key)
}

// primaryOf returns the text that m's Prefix and Suffix wrap around key, and true. It returns "" and
// false when key is outside m's family.
func primaryOf(m Match, key string) (string, bool) {
	if !m.Contains(key) {
		return "", false
	}
	return key[len(m.Prefix) : len(key)-len(m.Suffix)], true
}
