| Benchmark | Before ns/op | After ns/op | Before B/op | After B/op | Before allocs/op | After allocs/op |
|---|---:|---:|---:|---:|---:|---:|
| BenchmarkQualificationContainerStats/ascii-4 | 308813 | 192964 | 16752 | 4464 | 264 | 8 |
| BenchmarkQualificationContainerStats/unicode-4 | 417415 | 301310 | 16752 | 4464 | 264 | 8 |
| BenchmarkQualificationExtraction/article.html-4 | 608927 | 584873 | 80901 | 80840 | 847 | 845 |
| BenchmarkQualificationExtraction/docs.html-4 | 514866 | 549503 | 88056 | 88158 | 788 | 788 |
| BenchmarkQualificationExtraction/forum.html-4 | 418441 | 432545 | 56248 | 56165 | 516 | 516 |
| BenchmarkQualificationExtraction/complex.html-4 | 553699 | 601378 | 66815 | 66572 | 723 | 722 |
| BenchmarkQualificationCacheHit-4 | 3218 | 2843 | 2944 | 2944 | 21 | 21 |
| BenchmarkQualificationRanking-4 | 476819 | 669180 | 110544 | 110544 | 1681 | 1681 |
