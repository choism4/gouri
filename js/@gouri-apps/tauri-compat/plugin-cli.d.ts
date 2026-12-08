export interface ArgMatch {
  /**
   * string if takes value
   * boolean if flag
   * string[] or null if takes multiple values
   */
  value: string | boolean | string[] | null;
  /** Number of occurrences */
  occurrences: number;
}

export interface SubcommandMatch {
  name: string;
  matches: CliMatches;
}

export interface CliMatches {
  args: Record<string, ArgMatch>;
  subcommand: SubcommandMatch | null;
}

/** Parse the arguments provided to the current process and get the matches using the configuration defined in `plugins.cli`. */
export declare function getMatches(): Promise<CliMatches>;
