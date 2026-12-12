/// A reported zero is meaningful. A missing counter or partial token sample
/// cannot establish either a cache hit or a miss.
int? reportedCacheTokens(Object? input, Object? cached, Object? incomplete) =>
    input is int &&
        cached is int &&
        cached >= 0 &&
        cached <= input &&
        (incomplete == null || incomplete == 0)
    ? cached
    : null;
