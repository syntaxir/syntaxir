# Text Form

The engine's printer writes a module as text: one line per rule and per node, with the children of a node indented by two
spaces under it. This chapter explains how to read that text. It is a readable form, not a format to parse, and it may
change before the first release. With attributes, each node line ends with the node's attributes in brackets.

## Rule Lines

A rule line is `rule`, the rule's ID and name, then the following that apply, in this order: `want`; the policy flags
`memo`, `transient`, `plain`, `leader`, `splice` and `novalue`; `seen=n`; `vars=[...]`; `scope=[names]`; `twin=id`;
the finish, which is `=> expr` for an action, `splice`, or `scope-value` with the shape; `as Type` if the rule's
value is converted to a node type; and `direct=[held name, same concat($n:name), shared concat($n:name)]` with the rule's
[direct lists](actions.md#direct-lists), if it records any. The rule's body follows, indented one level.

## Node Lines

| Node | Printed as |
|:--|:--|
| `Lit` | `lit "text"`, or `lit "text"i` if case-insensitive |
| `ClassNode` | `class [a-z]`: ranges, with `^` after the bracket if negated. A code point that is not a printable ASCII character, or is `-`, `]`, `\` or `^`, is written `\uXXXX` |
| `Any`, `Cut`, `Succeed`, `FailNode`, `Seq`, `Opt`, `Text`, `Drop`, `Recover`, `Stream`, `Terminal` | `any`, `cut`, `succeed`, `fail`, `seq`, `opt`, `text`, `drop`, `recover`, `stream`, `terminal` |
| `Anchor` | `anchor begin-input`, `end-input`, `begin-line` or `end-line` |
| `Choice` | `choice`, with each alternative as an `alt` line, followed by ` guard=` and the first terminal, and ` class` for a guarded class |
| `Repeat` | `repeat min max`, then ` scope=[names]`, ` project=name`, ` site=n`, ` scan-site=n`, ` run=n` and ` resume=n` if present, and ` shiftable` after a resume number whose elements may move and ` seeded` after one of a seeded repetition |
| `Look` | `and` or, if negative, `not` |
| `Call` | `call id:name`, then ` level=n` if not 0 |
| `Nest` | `nest id:name` |
| `OperatorsRule` | `operators`, then its lines: `skip`, `operand` and `op id kind assoc level=n`, each with `scope=[names]`, the shape, ` => action` if it has one, and its body below |
| `Capture` | `capture slot name`, then ` project=field` if present |
| `Pred`, `BindNode` | `pred expr`, `bind name = expr` |
| `Label` | `error "message"` or `diagnostic "message"`, then ` missing-scope` if the message labels inserted tokens |
| `Missing` | `missing`, then ` site=n` if present; its body follows |
| `Scan` | `scan class min max`, or `scan any min max`, then ` scan-site=n` if present |
| `ClassRun` | `classrun` and its classes |

A first terminal is a class, or a quoted code point, with `i` after it if case-insensitive, and `+n` for a depth n.
The shape is written `(elems,k=n,mode=n,tuple,shared,scope-own)`, or with `scope-wrap` in place of `scope-own`, with the
parts that do not apply left out.

## Attributes

With attributes, a node line ends with `[` and the following that apply, separated by spaces, and `]`: `want` and the
shape; `own`; `nullable`, or `nullable-ins` for a node that is NullableIns but not Nullable; `first=` and the first terminal;
and the effects, separated by commas, named `consume`, `fail`, `expect`, `capture[slots]`, `bind`, `recover`, `cut`,
`raise`, `call` and `commit`.

## Action Expressions

An action expression is printed as follows: a string constant quoted; `$slot:name` for a slot; `param:name`, `$lhs`, `$rhs`, `$op` and
`$value` for locals; `var:name`; `x.Name` for a member; `Type{Field: expr, ...}` for a struct, with `!` after the closing brace
for the final struct of a rule or line; `Node(expr)` for a conversion; `(a, b)` for a tuple; `f(args)` for a built-in, with `#n` after `f` in a rule's action for an element-wise call numbered n, `+pos` after that for one that reads positions and `+range` after that for one that reads the build range (`map#1(...)`, `filter#2+pos(...)`, `map#3+pos+range(...)`);
`fn(params) body` for a lambda; and `(a op b)` and `opx` for operations.

## Example

The example grammar is the following.

```sxir
package list

type Item = { Name node[string] }

@start
rule main = items:item+ $$

rule item Item = ws n:name ("," / ";")? => Item{Name: $n}

rule name node[string] = [a-z]+ #atomic

rule ws = [ \t]*
```

The module as built from the compiled grammar, printed without attributes:

```text
rule 0 main want memo transient scope=[items] scope-value(elems,k=1,mode=2,tuple)
  seq
    capture 0 items
      repeat 1 -1 resume=1 shiftable
        call 1:item
    anchor end-input
rule 1 item memo transient scope=[n] => Item{Name: $0:n}!
  seq
    call 4:ws
    capture 0 n
      call 2:name
    opt
      choice
        alt
          lit ","
        alt
          lit ";"
rule 2 name want memo transient plain scope-value(k=1,mode=1)
  text
    repeat 1 -1 scan-site=1
      class [a-z]
rule 3 ws want memo transient plain twin=4 scope-value(k=1,mode=1)
  repeat 0 -1 scan-site=3 resume=2 shiftable
    class [\u0020\u0009]
rule 4 ws memo transient plain novalue
  repeat 0 -1 scan-site=3
    class [\u0020\u0009]
```

Rule 1 calls rule 4, the value-free twin of `ws`, because it wants no value there. The action's
`$0:n` is slot 0, named `n`; the final `!` marks the action expression that makes the rule's own value.

The same module after guards and scans were introduced and analysis was run, printed with attributes (rules 0 to 2):

```text
rule 0 main want memo transient scope=[items] scope-value(elems,k=1,mode=2,tuple)
  seq [want(elems,k=1,mode=2,tuple) consume,fail,expect,capture[0],raise,call]
    capture 0 items [want(k=1,mode=1,tuple) consume,fail,expect,capture[0],raise,call]
      repeat 1 -1 resume=1 shiftable [want(k=1,mode=1) consume,fail,expect,raise,call]
        call 1:item [want(k=1,mode=1) consume,fail,expect,raise,call]
    anchor end-input [want(k=0,mode=0,tuple) nullable fail,expect]
rule 1 item memo transient scope=[n] => Item{Name: $0:n}!
  seq [consume,fail,expect,capture[0],call]
    call 4:ws [nullable consume,expect,call]
    capture 0 n [consume,fail,expect,capture[0],call]
      call 2:name [want(k=1,mode=1) consume,fail,expect,call]
    opt [nullable consume,expect]
      choice [consume,fail,expect]
        alt guard=','
          lit "," [first=',' consume,fail,expect]
        alt guard=';'
          lit ";" [first=';' consume,fail,expect]
rule 2 name want memo transient plain scope-value(k=1,mode=1)
  text [want(k=1,mode=1) consume,fail,expect]
    scan [a-z] 1 -1 scan-site=1 [consume,fail,expect]
```

`name` shows a `Scan` in place of the value-free repetition under `#atomic`; `item` shows the guards of the two
alternatives. The twin `ws` (rule 4) becomes `scan [\u0020\u0009] 0 -1`.

