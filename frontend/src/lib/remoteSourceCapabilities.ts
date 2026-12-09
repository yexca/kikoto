import type { FileSource, LibrarySource } from "@/lib/api";

/** Capability a remote source declares when its API can describe works. */
export const METADATA_CAPABILITY = "metadata";

const METADATA_SOURCE_TYPES = new Set(["kikoeru_compatible", "kikoeru_compatible_number178"]);

/** Remote source types that hold a work's files; an index source such as DLTree holds none. */
const FILE_SOURCE_TYPES = new Set([...METADATA_SOURCE_TYPES, "openlist"]);

/** Whether a remote source holds files a viewer can browse, play, track, cache, and fetch. */
export function remoteSourceServesFiles(source: Pick<LibrarySource, "sourceType">): boolean {
  return FILE_SOURCE_TYPES.has(source.sourceType);
}

/**
 * Whether a source describes works: lists them with covers, tags, circles, and
 * voice actors, and ranks popular works. A source without a catalog, such as
 * OpenList, only knows the work folders it holds.
 */
export function sourceHasCatalog(source: Pick<LibrarySource, "sourceType" | "catalog">): boolean {
  return source.catalog ?? METADATA_SOURCE_TYPES.has(source.sourceType);
}

/** The public source list reports capability without exposing its endpoint or configuration. */
export function librarySourceProvidesMetadata(source: LibrarySource): boolean {
  return METADATA_SOURCE_TYPES.has(source.sourceType) && source.metadataCapable !== false;
}

/**
 * Whether a source declares the metadata capability. A remote source without
 * a declared list keeps its type's default; an explicit list is authoritative.
 */
export function sourceProvidesMetadata(source: Pick<FileSource, "sourceType" | "config">): boolean {
  if (!METADATA_SOURCE_TYPES.has(source.sourceType)) return false;
  const capabilities = source.config.capabilities;
  return capabilities === undefined || capabilities.includes(METADATA_CAPABILITY);
}

/** Returns config with the metadata capability declared on or off. */
export function withMetadataCapability(config: FileSource["config"], enabled: boolean): FileSource["config"] {
  return { ...config, capabilities: enabled ? [METADATA_CAPABILITY] : [] };
}
