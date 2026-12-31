# Keyed Hash

Arata Furukawa · Last revised 2026-12-31

This proof bounds how many entries and records of other keys a [search by
hash](../runtime/parsing.md#searches-by-hash) passes, in expectation over the secret of the hash:
the bound $S(n)$ of that section. It uses no assumption on the keys but that they were fixed before
the secret was drawn.

## Setting

**Backends.** Each backend has a prime $p$ and a number $M$ of hashes:

| Backend | $p$ | $M$ |
|:--|:--|:--|
| The engine and generated Go | $2^{61} - 1$ | $2^{32} - 1$ |
| Generated TypeScript | $2^{31} - 1$ | $2^{30} - 1$ |

**Words.** A key is written as a sequence of **words**, whole numbers from 0 to $p - 1$: one for the
rule, one for the level of the call and the mode in which it runs, and those of the value of each
variable. Keys that differ have sequences that differ. The type of each variable of a rule is fixed:
an int, a string or a bool. A variable without a value has a word that begins none of these. An int
has a fixed number of words or, in TypeScript, one word or a mark and three more. A string has its
length and then its content, 7 bytes or one UTF-16 unit to a word, or a mark and the number of the
assignment that bound it. So the sequence can be read back from its start.

**Hash.** Let $w_1, \dots, w_l$ be the words of a key, and

$$P(X) = X^l + w_1 X^{l-1} + \dots + w_l.$$

- In Go the **inner value** of the key is $h = P(x) \bmod p$, and $u = (a h^2 + b h + c) \bmod p$.
  The secret is $(x, a, b, c)$.
- In TypeScript the inner value is the pair $(h, h') = (P(x) \bmod p, P(x') \bmod p)$, and
  $u = (a h^2 + b h + a' h'^2 + b' h' + c) \bmod p$. The secret is $(x, x', a, b, a', b', c)$.

The **hash** of the key is $1 + (u \bmod M)$. The numbers of the secret are independent and uniform
from 0 to $p - 1$.

**Table.** The entries that a search by hash passes stand in a table of numbered slots. An entry
goes to the slot of the hash of its key or, where that is taken, to the first free slot after it,
and no entry is removed. A search goes through the slots from the hash of its key to the entry of
the key or to the first free slot, and **passes** the entries of other keys on the way. The records
of a run site stand in lists instead, one for each hash, and a search passes those of its list.

**What is fixed.** The texts, the edits and the options are fixed before the secret is drawn, and
nothing stops a parse but its outcome, a compute limit or a memory limit. Neither the units nor the
count of the memory depends on the secret. So the keys that a parse holds and the order in which it
stores and searches them are fixed as well, since nothing that a parse reports or stores depends on
the secret but the hashes themselves. A caller who chooses the next text by the outcomes of earlier
parses therefore learns nothing about the secret.

**What is outside the claim.**

- The slots are kept in a map of the host language, by their numbers. A step is one slot looked up,
  and what the host's map does for one lookup, with a hash of its own, is not counted.
- A caller who measures the time of parses can learn about the secret.
- A deadline, or a signal that a caller sends while a parse runs, stops a parse at a point that can
  depend on the secret. The searches of the stopped parse are the first ones of the same parse
  without that stop, so what they pass is at most what that one passes, and the bounds hold with the
  searches and the events of that one. They are not claimed with those that the stopped parse made,
  nor for the later parses of the same Document.
- A generator of random numbers is taken to give uniform and independent ones. The hashes made in
  TypeScript while the host refuses random numbers have a known secret, and nothing is claimed of
  them.

**One search.** Fix a key $y$ that is searched and $n \ge 1$ other keys, all different, which are
the others at its place: at the position, at the run site, or at the two positions that an edit
joins. Let $m$ be the greatest number of words of one of the $n + 1$ keys. Write

$$q = \frac{1}{M} + \frac{1}{p}, \qquad \alpha = n q, \qquad
\delta = \begin{cases} m / p & \text{in Go} \\ (m / p)^2 & \text{in TypeScript.} \end{cases}$$

## Lemma 1 (Equal Inner Values)

Two different keys of the $n + 1$ have equal inner values with probability at most $\delta$.

*Proof.* Their polynomials $P_1$ and $P_2$ differ modulo $p$. If the keys have equally many words,
some coefficient differs, since the words are below $p$. If not, the degrees differ, and both
leading coefficients are 1. So $P_1 - P_2$ is a nonzero polynomial of degree at most $m$ over the
field of $p$ elements and has at most $m$ roots. The values are equal only where $x$ is a root,
which has probability at most $m / p$. In TypeScript $x'$ must be a root as well, and it is
independent of $x$. $\square$

## Lemma 2 (Three Hashes Are Independent)

Fix the points of the secret, and so all inner values. The hashes of up to three keys with different
inner values are independent, and each hash has any given value with probability at most $q$.

*Proof.* It is enough to show for three inner values that $(u_1, u_2, u_3)$ is uniform over the
triples of numbers below $p$. It is a linear image of the uniform coefficients, so this holds when
the three rows of the linear map are independent.

- *Go.* The rows are $(h_i^2, h_i, 1)$ with three different $h_i$, a Vandermonde matrix, whose
  determinant is not 0 modulo $p$.
- *TypeScript.* The rows are $(h_i^2, h_i, h_i'^2, h_i', 1)$. Let $\sum_i c_i$ times the rows be 0.
  Then $\sum_i c_i h_i^k = 0$ for $k = 0, 1, 2$. Collect the terms of equal $h_i$: at most three
  different numbers remain, so by the Vandermonde matrix the $c_i$ of each group of equal $h_i$ add
  up to 0. The same holds of each group of equal $h_i'$. Suppose $c_1 \ne 0$. Then key 1 shares
  $h_1$ with another key, say 2, and $h_1'$ with another one. That one is not 2, since the pairs
  differ, so it is 3. Key 3 does not share $h_1$: else all three would have one $h$ and so three
  different $h'$, and key 1 would share $h_1'$ with none. So key 3 is alone in its group of equal
  $h$, and $c_3 = 0$. The group $\{1, 3\}$ of equal $h'$ does not hold key 2, whose $h'$ differs
  from $h_1'$, so $c_1 + c_3 = 0$ and $c_1 = 0$, a contradiction. By symmetry every $c_i$ is 0.

A hash $t$ comes from the $u$ below $p$ with $u \bmod M = t - 1$, at most
$\lceil p / M \rceil \le p / M + 1$ of them, so it has probability at most $(p / M + 1) / p = q$.
$\square$

## Lemma 3 (Runs of Taken Slots)

Place the $n$ other keys in the table, without $y$. Let $v$ be the hash of $y$, and let $R$ be the
length of the longest sequence of consecutive taken slots that contains $v$, the **run** of $v$, or
0 if $v$ is free.

1. The search for $y$ passes at most $R$ entries, whichever of the other keys the table holds when
   it is made and whether or not it holds $y$.
2. If the run starts at slot $s$ and $t$ is a slot of it, then at least $t - s + 1$ of the $n$ keys
   have hashes from $s$ to $t$.
3. Let $R \ge 4B$ for a whole number $B \ge 1$ and $R < 8B$, and divide the slots into blocks of $B$
   consecutive ones. One of the 12 blocks from the 8th before that of $v$ to the 3rd after it holds
   the hashes of at least $3B / 4$ of the $n$ keys.

*Proof.* 1. A slot once taken stays taken, and which slots are taken in the end does not depend on
the order in which the keys are placed: exchanging two keys placed one after the other leaves the
same slots taken. So the slots taken by some of the $n$ keys are among those taken by all of them.
If the table does not hold $y$, the search ends at the first free slot from $v$ on, which is at or
before the end of the run. If it holds $y$, then $y$ went to the first slot from $v$ on that the
keys placed before it had left free, which is at or before the first slot from $v$ on that all $n$
others leave free, and the search passes the slots from $v$ to that of $y$.

2. The slot before $s$ is free, so no key with a hash before $s$ stands at or after $s$. A key
   stands at or after its hash. So the $t - s + 1$ keys in the slots from $s$ to $t$ have their
   hashes from $s$ to $t$.

3. Let $t$ be the last slot of the fourth block that the run meets, counted from its start $s$.
   These blocks hold at least $1 + 3B$ and at most $4B$ slots from $s$ to $t$, so $t$ belongs to the
   run. By 2, at least $3B$ keys have their hashes in these four blocks, so one block has at least
   $3B / 4$. Since $v$ belongs to the run and $R < 8B$, $v - s < 8B$, so the block of $s$ is at most
   the 8th before that of $v$, and it is not after it. The four blocks are thus among those from the
   8th before to the 3rd after. $\square$

In Go the slots are a cycle of $2^{32}$, before and after are meant along the cycle, and the lemma
is used where $B$ is a power of 2 that divides it and where fewer than half of the slots are taken,
so that a run has a start. In TypeScript no search comes to the end of the slots, since the hashes
lie below $2^{30}$ and the slots go on to $2^{32}$.

## Theorem (Entries That a Search Passes)

Let $\alpha < 1/2$. Then the search for $y$ passes in expectation at most

$$32\, n \delta + \alpha \left( 9 + \frac{96\, (1 + n \delta) \log_2 n}{(1/2 - \alpha)^2} \right)$$

entries of other keys in a table, and at most $n \delta + \alpha$ records of other keys in a list.

*Proof.* Let $k$ be the number of the $n$ keys whose inner value is that of $y$. By Lemma 1,
$\mathbb{E}\, k \le n \delta$. All of these have the hash $v$. Call the others the **free** keys,
with $n' \le n$ of them.

*Lists.* The list of $v$ holds the $k$ keys and the free keys with the hash $v$. Given the inner
values and $v$, a free key has the hash $v$ with probability at most $q$ by Lemma 2. This gives
$n \delta + n q$.

*Tables.* By Lemma 3 it is enough to bound $\mathbb{E}\, R$. Exactly one of these cases holds.

1. *$R = 0$.* It adds nothing.
2. *$1 \le R \le 3$ and $k \ge 1$.* Then $R \le 3k$.
3. *$1 \le R \le 3$ and $k = 0$.* By 2 of Lemma 3 some key has its hash at the start of the run,
   which is $v$, $v - 1$ or $v - 2$, and it is a free key. Given the inner values and $v$, this has
   probability at most $3 n q$ by Lemma 2. So the case adds at most $3 \cdot 3 \alpha = 9 \alpha$.
4. *$4B \le R < 8B$ with $B = 2^i$, $i \ge 0$, and $k > B / 4$.* Then $R < 8B < 32k$.
5. *$4B \le R < 8B$ with $B = 2^i$, $i \ge 0$, and $k \le B / 4$.* By 3 of Lemma 3 one of 12 blocks,
   which are given by $v$, holds the hashes of at least $3B / 4$ keys, so of at least
   $3B / 4 - k \ge B / 2$ free keys. Let $Y$ be the number of free keys with hashes in one given
   block.

   Fix the inner values and $v$. Let the free keys have $r$ different inner values, the $j$-th
   shared by $g_j$ keys. Then $Y = \sum_j g_j Z_j$, where $Z_j$ is 1 if the hash of the $j$-th value
   lies in the block and 0 otherwise. By Lemma 2, for the inner value of $y$ and any two others, the
   $Z_j$ are pairwise independent given $v$, and each is 1 with probability at most $B q$. So
   $$\mathbb{E}\, Y \le n B q = \alpha B, \qquad \operatorname{Var} Y = \sum_j g_j^2 \operatorname{Var} Z_j \le G B q, \qquad G = \sum_j g_j^2.$$
   By Chebyshev's inequality $Y \ge B / 2$ has probability at most
   $$\frac{G B q}{(1/2 - \alpha)^2 B^2} = \frac{G q}{(1/2 - \alpha)^2 B}.$$
   $G$ counts the ordered pairs of free keys of one inner value, each key with itself included. So
   $\mathbb{E}\, G \le n + n (n - 1) \delta \le n (1 + n \delta)$ by Lemma 1. Over the 12 blocks,
   and with $R < 8B$, the case adds for one $i$ at most
   $$12 \cdot 8B \cdot \frac{n (1 + n \delta)\, q}{(1/2 - \alpha)^2 B} = \frac{96\, \alpha\, (1 + n \delta)}{(1/2 - \alpha)^2}.$$
   Since $4 \cdot 2^i \le R \le n$, there are at most $\log_2 n$ such $i$.

Cases 2 and 4 exclude each other, and so do the values of $i$ in case 4, so together they add at
most $32\, \mathbb{E}\, k \le 32\, n \delta$. The sum is the bound. $\square$

## Corollary (The Bound S)

Let $S(n)$ be the least of $n$ and, where $\alpha < 1/2$ and $n m < 2^{52}$ in Go or
$n m^2 < 2^{52}$ in TypeScript,

$$\frac{1}{16} + \alpha \left( 9 + \frac{97 \log_2 n}{(1/2 - \alpha)^2} \right),$$

and let $S(0) = 0$. Then a search among $n$ other keys passes in expectation at most $S(n)$ entries
or records of other keys, and $S$ does not decrease as $n$ grows, for one $m$.

*Proof.* No search passes a key twice, so $n$ is a bound. In Go
$n \delta = n m / p \le (2^{52} - 1) / (2^{61} - 1) < 2^{-9}$. In TypeScript
$n \delta = n m^2 / p^2 < 2^{52} / (2^{31} - 1)^2 < 2^{-9}$. So $32\, n \delta < 1/16$ and
$96\, (1 + n \delta) < 97$, and the theorem gives the second bound for tables. The one for lists is
smaller. Both bounds grow with $n$, and so does the least of them; where the conditions fail,
$S(n) = n$ is not below the values before. $\square$

| $n$ | $S(n)$ in Go | $S(n)$ in TypeScript |
|:--|:--|:--|
| $2^{12}$ | 0.07 | 0.09 |
| $2^{16}$ | 0.16 | 0.64 |
| $2^{20}$ | 1.97 | 11.6 |
| $2^{22}$ | 8.5 | 51.4 |

The values are rounded up. $S$ is no constant: beyond these numbers of keys it grows like
$n \log n / M$.

## Corollary (Searches of a Parse)

Let a parse, or an edit, make $s$ searches by hash, let none of them have more than $n$ other keys
at its place, and let no key have more than $m$ words. Then all of them together pass in expectation
at most $s \cdot S(n)$ entries and records of other keys. If the search $i$ does at most $z_i$ steps
for each one that it passes, the steps are in expectation at most $S(n) \sum_i z_i$.

*Proof.* The searches, their number and the $z_i$ are fixed before the secret is drawn
([Setting](#setting)). The expectation of a sum is the sum of the expectations, whether or not the
searches are independent. $\square$

This is a bound on the sum over the searches of a parse, not on the search that passes the most, and
not on what a parse passes with one unlucky secret. By Markov's inequality the sum exceeds $r$ times
its bound with probability at most $1 / r$.

## What the Tests Check

The tests hold the hashes of the libraries of generated Go and TypeScript to the formulas of the
[Setting](#setting), on one list of keys and secrets. The other steps are tried on a model of both
constructions with small primes:

- Lemma 1 at every point, or pair of points, of two primes, for keys of up to three words and of
  different lengths.
- Lemma 2 for every choice of the coefficients: that three numbers $u$ are independent, that four
  are not in TypeScript, and how many $u$ share a remainder.
- Lemma 3 on tables with random hashes, with a part of the other keys placed before or after $y$ or
  not at all; and on three tables that show its constants to be the least possible: the 8th block
  before, the 3rd after, and $3B / 4$ but for less than one key.
- The theorem by the mean number of entries passed under random secrets, for the primes of the
  backends and a small $M$, among keys that count up and keys chosen to share an inner value at one
  point. The mean lies far below the bound, so this finds only a large error.
