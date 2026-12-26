(dag
  (meta
    (name "telemetry-scoring-fixture")
    (entry "fn:main@1")
    (node-count 12)
    (planted-bug
      (node "fn:calc-ratio@1")
      (hops-from-entry 3)
      (fault "Divides by (- max-val min-val) without guarding zero-spread uniform windows")))

  ;; Hop 0: Entry point
  (node
    (id "fn:main@1")
    (name "main")
    (arity 2)
    (deps ("fn:ingest-samples@1" "fn:score-batch@1" "fn:format-report@1"))
    (invariants ("(non-empty? raw-samples)" "(string? source-tag)"))
    (body
      (define (main raw-samples source-tag)
        (let ((cleaned (ingest-samples raw-samples)))
          (let ((scored (score-batch cleaned)))
            (format-report source-tag scored))))))

  ;; Hop 1 (Branch A — Distractor): Input sanitization
  (node
    (id "fn:ingest-samples@1")
    (name "ingest-samples")
    (arity 1)
    (deps ("fn:clamp-outlier@1" "fn:strip-nil@1"))
    (invariants ("(non-empty? xs)"))
    (body
      (define (ingest-samples xs)
        (clamp-outlier (strip-nil xs)))))

  ;; Hop 1 (Branch B — Causal Path): Scoring coordinator
  (node
    (id "fn:score-batch@1")
    (name "score-batch")
    (arity 1)
    (deps ("fn:normalize-window@1" "fn:apply-weight@1"))
    (invariants ("(non-empty? samples)"))
    (body
      (define (score-batch samples)
        (let ((normed (normalize-window samples)))
          (apply-weight normed 100)))))

  ;; Hop 1 (Branch C — Distractor): Output formatting
  (node
    (id "fn:format-report@1")
    (name "format-report")
    (arity 2)
    (deps ("fn:audit-meta@1" "fn:pad-label@1"))
    (invariants ("(string? tag)" "(non-empty? values)"))
    (body
      (define (format-report tag values)
        (list (audit-meta (pad-label tag)) values))))

  ;; Hop 2 (Branch A — Distractor leaf)
  (node
    (id "fn:strip-nil@1")
    (name "strip-nil")
    (arity 1)
    (deps ())
    (invariants ("(non-empty? xs)"))
    (body
      (define (strip-nil xs)
        (if (eq? (first xs) nil)
            (rest xs)
            xs))))

  ;; Hop 2 (Branch A — Distractor leaf)
  (node
    (id "fn:clamp-outlier@1")
    (name "clamp-outlier")
    (arity 1)
    (deps ())
    (invariants ("(non-empty? xs)"))
    (body
      (define (clamp-outlier xs)
        (if (> (first xs) 1000)
            (cons 1000 (rest xs))
            xs))))

  ;; Hop 2 (Branch B — Causal Path): Window normalization
  (node
    (id "fn:normalize-window@1")
    (name "normalize-window")
    (arity 1)
    (deps ("fn:window-bounds@1" "fn:calc-ratio@1"))
    (invariants ("(non-empty? xs)"))
    (body
      (define (normalize-window xs)
        (let ((bounds (window-bounds xs)))
          (calc-ratio (first xs) (first bounds) (first (rest bounds)))))))

  ;; Hop 2 (Branch B — Distractor leaf)
  (node
    (id "fn:apply-weight@1")
    (name "apply-weight")
    (arity 2)
    (deps ())
    (invariants ("(number? ratio)" "(number? scale)"))
    (body
      (define (apply-weight ratio scale)
        (* ratio scale))))

  ;; Hop 2 (Branch C — Distractor leaf)
  (node
    (id "fn:audit-meta@1")
    (name "audit-meta")
    (arity 1)
    (deps ())
    (invariants ("(string? label)"))
    (body
      (define (audit-meta label)
        (list "v1" label))))

  ;; Hop 2 (Branch C — Distractor leaf)
  (node
    (id "fn:pad-label@1")
    (name "pad-label")
    (arity 1)
    (deps ())
    (invariants ("(string? s)"))
    (body
      (define (pad-label s)
        (if (non-empty? s) s "default"))))

  ;; Hop 3 (Branch B — Causal Path): Bounds helper
  (node
    (id "fn:window-bounds@1")
    (name "window-bounds")
    (arity 1)
    (deps ())
    (invariants ("(non-empty? xs)"))
    (body
      (define (window-bounds xs)
        (list (min-val xs) (max-val xs)))))

  ;; Hop 3 (Branch B — Causal Path): PLANTED BUG
  ;; Fails with division-by-zero when all samples in the window are identical (e.g. '(42 42 42)),
  ;; where min-v == max-v and (- max-v min-v) evaluates to 0.
  (node
    (id "fn:calc-ratio@1")
    (name "calc-ratio")
    (arity 3)
    (deps ())
    (invariants ("(number? x)" "(number? min-v)" "(number? max-v)" "(<= min-v max-v)"))
    (body
      (define (calc-ratio x min-v max-v)
        (/ (- x min-v) (- max-v min-v))))))