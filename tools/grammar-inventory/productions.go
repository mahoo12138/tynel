package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
)

// formProductions 建立全部细粒度 GrammarForm 与上游 TypeScript / ECMA-262 语法产生式
// 及 typescript-go internal/parser/parser.go 解析方法之间的显式映射。
//
// 设计原则：TypeScript 7.0.2 的 351 个 ast.Kind 只是上游节点清单；
// 通过将每条 GrammarForm 绑定到具体语法产生式与上游解析入口，使兼容矩阵直接对齐语言文法本身。
var formProductions = map[string][]GrammarProductionRef{
	// ComputedPropertyName
	"computed-prop.well-known-symbol": {
		{Production: "ComputedPropertyName : [ AssignmentExpression ] (Well-Known Symbol Protocol)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseComputedPropertyName"},
	},
	"computed-prop.dynamic-key": {
		{Production: "ComputedPropertyName : [ AssignmentExpression ] (Dynamic Key)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseComputedPropertyName"},
	},

	// Parameter
	"param.required": {
		{Production: "RequiredParameter : BindingIdentifier TypeAnnotation?", GrammarSpec: "TypeScript", UpstreamParserFunc: "parseParameter"},
	},
	"param.optional-default-rest": {
		{Production: "OptionalParameter : BindingIdentifier ? TypeAnnotation? | BindingIdentifier TypeAnnotation? Initializer", GrammarSpec: "TypeScript", UpstreamParserFunc: "parseParameter"},
		{Production: "RestParameter : ... BindingIdentifier TypeAnnotation?", GrammarSpec: "TypeScript", UpstreamParserFunc: "parseParameter"},
	},
	"param.destructured": {
		{Production: "RequiredParameter : BindingPattern TypeAnnotation?", GrammarSpec: "TypeScript", UpstreamParserFunc: "parseParameter"},
	},
	"param.ctor-property": {
		{Production: "ParameterProperty : AccessibilityModifier? readonly? BindingIdentifierOrPattern TypeAnnotation? Initializer?", GrammarSpec: "TypeScript", UpstreamParserFunc: "parseParameter"},
	},
	"param.generic-optional-default-rest": {
		{Production: "CallSignature : TypeParameters ( ParameterList[Optional/Default/Rest] )", GrammarSpec: "TypeScript", UpstreamParserFunc: "parseParameter"},
	},

	// MethodDeclaration
	"method-decl.class-instance": {
		{Production: "ClassElement : MethodDefinition (Instance)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseMethodDeclaration"},
	},
	"method-decl.class-static": {
		{Production: "ClassElement : static MethodDefinition", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseMethodDeclaration"},
	},
	"method-decl.class-private": {
		{Production: "MethodDefinition : PrivateIdentifier ( UniqueFormalParameters ) { FunctionBody }", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseMethodDeclaration"},
	},
	"method-decl.class-generic": {
		{Production: "MethodDeclaration : PropertyName TypeParameters ( ParameterList? ) TypeAnnotation? FunctionBody", GrammarSpec: "TypeScript", UpstreamParserFunc: "parseMethodDeclaration"},
	},
	"method-decl.class-async": {
		{Production: "AsyncMethod : async PropertyName ( UniqueFormalParameters ) { AsyncFunctionBody }", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseMethodDeclaration"},
	},
	"method-decl.class-generator": {
		{Production: "GeneratorMethod : * PropertyName ( UniqueFormalParameters ) { GeneratorBody }", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseMethodDeclaration"},
	},
	"method-decl.object-literal": {
		{Production: "PropertyDefinition : MethodDefinition (ObjectLiteral)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseMethodDeclaration"},
	},

	// GetAccessor
	"get-accessor.class-instance": {
		{Production: "ClassElement : get ClassElementName ( ) { FunctionBody }", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseAccessorDeclaration"},
	},
	"get-accessor.class-static": {
		{Production: "ClassElement : static get ClassElementName ( ) { FunctionBody }", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseAccessorDeclaration"},
	},
	"get-accessor.class-private": {
		{Production: "ClassElement : get PrivateIdentifier ( ) { FunctionBody }", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseAccessorDeclaration"},
	},
	"get-accessor.object-literal": {
		{Production: "PropertyDefinition : get PropertyName ( ) { FunctionBody }", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseAccessorDeclaration"},
	},

	// SetAccessor
	"set-accessor.class-instance": {
		{Production: "ClassElement : set ClassElementName ( PropertySetParameterList ) { FunctionBody }", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseAccessorDeclaration"},
	},
	"set-accessor.class-static": {
		{Production: "ClassElement : static set ClassElementName ( PropertySetParameterList ) { FunctionBody }", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseAccessorDeclaration"},
	},
	"set-accessor.class-private": {
		{Production: "ClassElement : set PrivateIdentifier ( PropertySetParameterList ) { FunctionBody }", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseAccessorDeclaration"},
	},
	"set-accessor.object-literal": {
		{Production: "PropertyDefinition : set PropertyName ( PropertySetParameterList ) { FunctionBody }", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseAccessorDeclaration"},
	},

	// TypePredicate
	"type-predicate.param-is": {
		{Production: "TypePredicate : Identifier is Type", GrammarSpec: "TypeScript", UpstreamParserFunc: "parseTypeOrTypePredicate"},
	},
	"type-predicate.asserts-param": {
		{Production: "TypePredicate : asserts Identifier (is Type)?", GrammarSpec: "TypeScript", UpstreamParserFunc: "parseAssertsTypePredicate"},
	},
	"type-predicate.asserts-this": {
		{Production: "TypePredicate : asserts this (is Type)? | this is Type", GrammarSpec: "TypeScript", UpstreamParserFunc: "parseThisTypePredicate"},
	},

	// TypeOperator
	"type-operator.keyof-readonly": {
		{Production: "TypeOperator : keyof Type | readonly Type", GrammarSpec: "TypeScript", UpstreamParserFunc: "parseTypeOperator"},
	},
	"type-operator.unique-symbol": {
		{Production: "TypeOperator : unique symbol", GrammarSpec: "TypeScript", UpstreamParserFunc: "parseTypeOperator"},
	},

	// ArrayLiteralExpression
	"array-lit.homogeneous-and-tuple": {
		{Production: "ArrayLiteral : [ ElementList ]", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseArrayLiteralExpression"},
	},
	"array-lit.sparse-elision": {
		{Production: "ArrayLiteral : [ Elision? ElementList , Elision ]", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseArrayLiteralExpression"},
	},

	// ObjectLiteralExpression
	"object-lit.static-shorthand-spread": {
		{Production: "ObjectLiteral : { PropertyDefinitionList? } (IdentifierReference | PropertyName : AssignmentExpression | ... AssignmentExpression)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseObjectLiteralExpression"},
	},
	"object-lit.method-or-accessor": {
		{Production: "ObjectLiteral : { MethodDefinition | get/set Accessor }", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseObjectLiteralExpression"},
	},

	// ElementAccessExpression
	"elem-access.array-tuple-optional": {
		{Production: "MemberExpression : MemberExpression [ Expression ] | OptionalChain : ?. [ Expression ]", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseElementAccessExpressionRest"},
	},
	"elem-access.string-index": {
		{Production: "MemberExpression : StringExpression [ NumericExpression ]", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseElementAccessExpressionRest"},
	},

	// FunctionExpression
	"func-expr.standard-and-async": {
		{Production: "FunctionExpression : async? function BindingIdentifier? ( FormalParameters ) { FunctionBody }", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseFunctionExpression"},
	},
	"func-expr.generator": {
		{Production: "GeneratorExpression : async? function * BindingIdentifier? ( FormalParameters ) { GeneratorBody }", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseFunctionExpression"},
	},

	// PrefixUnaryExpression
	"prefix-unary.value-ops": {
		{Production: "UnaryExpression : (+ | - | ~ | !) UnaryExpression", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parsePrefixUnaryExpression"},
	},
	"prefix-unary.stmt-inc-dec": {
		{Production: "UpdateExpression : (++ | --) UnaryExpression (Statement / ForUpdate)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parsePrefixUnaryExpression"},
	},
	"prefix-unary.value-inc-dec": {
		{Production: "UpdateExpression : (++ | --) UnaryExpression (Value Position)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parsePrefixUnaryExpression"},
	},

	// PostfixUnaryExpression
	"postfix-unary.stmt-inc-dec": {
		{Production: "UpdateExpression : LeftHandSideExpression (++ | --) (Statement / ForUpdate)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseUpdateExpression"},
	},
	"postfix-unary.value-inc-dec": {
		{Production: "UpdateExpression : LeftHandSideExpression (++ | --) (Value Position)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseUpdateExpression"},
	},

	// SpreadElement
	"spread.array-tuple-and-call": {
		{Production: "SpreadElement : ... AssignmentExpression (ArrayLiteral / Arguments)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseSpreadElement"},
	},
	"spread.generic-or-stdlib-call": {
		{Production: "Arguments : ( ... AssignmentExpression ) (Generic / Native Callee)", GrammarSpec: "TypeScript", UpstreamParserFunc: "parseSpreadElement"},
	},

	// OmittedExpression
	"omitted.array-destructuring-hole": {
		{Production: "ArrayBindingPattern : [ Elision BindingElementList? ]", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseArrayBindingElement"},
	},
	"omitted.sparse-array-hole": {
		{Production: "ElementList : Elision AssignmentExpression", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseArgumentOrArrayLiteralElement"},
	},

	// VariableStatement
	"var-stmt.module-const": {
		{Production: "LexicalDeclaration : const BindingList ; (Module Top-Level)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseVariableStatement"},
	},
	"var-stmt.block-const-let-using": {
		{Production: "LexicalDeclaration : (const | let | using | await using) BindingList ; (Block)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseVariableStatement"},
	},
	"var-stmt.module-let": {
		{Production: "LexicalDeclaration : let BindingList ; (Module Top-Level)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseVariableStatement"},
	},
	"var-stmt.var-decl": {
		{Production: "VariableStatement : var VariableDeclarationList ;", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseVariableStatement"},
	},
	"var-stmt.multi-declarator": {
		{Production: "BindingList : LexicalBinding , LexicalBinding", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseVariableStatement"},
	},

	// IfStatement
	"if-stmt.function-block": {
		{Production: "IfStatement : if ( Expression ) Statement (else Statement)? (Function / Block)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseIfStatement"},
	},
	"if-stmt.module-top-level": {
		{Production: "IfStatement : if ( Expression ) Statement (Module Top-Level)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseIfStatement"},
	},

	// ForStatement
	"for-stmt.bounded-loop": {
		{Production: "ForStatement : for ( LexicalDeclaration Expression ; Expression? ) Statement", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseForOrForInOrForOfStatement"},
	},
	"for-stmt.omitted-cond": {
		{Production: "ForStatement : for ( LexicalDeclaration? ; ; Expression? ) Statement", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseForOrForInOrForOfStatement"},
	},
	"for-stmt.module-top-level": {
		{Production: "ForStatement : for ( ... ) Statement (Module Top-Level)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseForOrForInOrForOfStatement"},
	},

	// ForInStatement
	"for-in.static-object-class": {
		{Production: "ForInOfStatement : for ( ForDeclaration in Expression ) Statement (Static Object/Class)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseForOrForInOrForOfStatement"},
	},
	"for-in.array": {
		{Production: "ForInOfStatement : for ( ForDeclaration in ArrayExpression ) Statement", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseForOrForInOrForOfStatement"},
	},
	"for-in.module-top-level": {
		{Production: "ForInOfStatement : for ( ForDeclaration in Expression ) Statement (Module Top-Level)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseForOrForInOrForOfStatement"},
	},

	// ForOfStatement
	"for-of.sync-iterable": {
		{Production: "ForInOfStatement : for ( ForDeclaration of AssignmentExpression ) Statement", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseForOrForInOrForOfStatement"},
	},
	"for-of.async-iterable": {
		{Production: "ForInOfStatement : for await ( ForDeclaration of AssignmentExpression ) Statement", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseForOrForInOrForOfStatement"},
	},
	"for-of.destructured-target": {
		{Production: "ForDeclaration : LetOrConst BindingPattern (in ForOfStatement)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseForOrForInOrForOfStatement"},
	},
	"for-of.module-top-level": {
		{Production: "ForInOfStatement : for await? ( ForDeclaration of AssignmentExpression ) Statement (Module Top-Level)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseForOrForInOrForOfStatement"},
	},

	// SwitchStatement
	"switch-stmt.exhaustive-and-empty-group": {
		{Production: "SwitchStatement : switch ( Expression ) CaseBlock (Exhaustive / Empty Case Group)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseSwitchStatement"},
	},
	"switch-stmt.non-empty-fallthrough": {
		{Production: "CaseClause : case Expression : StatementList (Non-Empty Fallthrough)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseSwitchStatement"},
	},

	// LabeledStatement
	"labeled-stmt.loop-or-switch": {
		{Production: "LabelledStatement : LabelIdentifier : (IterationStatement | SwitchStatement)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseExpressionOrLabeledStatement"},
	},
	"labeled-stmt.block-or-if": {
		{Production: "LabelledStatement : LabelIdentifier : (BlockStatement | IfStatement)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseExpressionOrLabeledStatement"},
	},

	// FunctionDeclaration
	"func-decl.top-level": {
		{Production: "FunctionDeclaration : async? function *? BindingIdentifier TypeParameters? ( FormalParameters ) TypeAnnotation? { FunctionBody } (Module Top-Level)", GrammarSpec: "TypeScript", UpstreamParserFunc: "parseFunctionDeclaration"},
	},
	"func-decl.nested": {
		{Production: "HoistableDeclaration : FunctionDeclaration (Nested Block)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseFunctionDeclaration"},
	},

	// ClassDeclaration
	"class-decl.top-level": {
		{Production: "ClassDeclaration : abstract? class BindingIdentifier TypeParameters? ClassHeritage { ClassBody } (Module Top-Level)", GrammarSpec: "TypeScript", UpstreamParserFunc: "parseClassDeclaration"},
	},
	"class-decl.local-block": {
		{Production: "Declaration : ClassDeclaration (Local Block)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseClassDeclaration"},
	},

	// EnumDeclaration
	"enum-decl.top-level-deterministic": {
		{Production: "EnumDeclaration : enum BindingIdentifier { EnumBody? } (Top-Level Deterministic)", GrammarSpec: "TypeScript", UpstreamParserFunc: "parseEnumDeclaration"},
	},
	"enum-decl.const-or-computed": {
		{Production: "EnumDeclaration : const? enum BindingIdentifier { ComputedEnumMember }", GrammarSpec: "TypeScript", UpstreamParserFunc: "parseEnumDeclaration"},
	},
	"enum-decl.local-block": {
		{Production: "Statement : EnumDeclaration (Local Block)", GrammarSpec: "TypeScript", UpstreamParserFunc: "parseEnumDeclaration"},
	},

	// ExportAssignment
	"export-assign.esm-default": {
		{Production: "ExportDeclaration : export default AssignmentExpression ;", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseExportAssignment"},
	},
	"export-assign.cjs-equals": {
		{Production: "ExportAssignment : export = Expression ;", GrammarSpec: "TypeScript", UpstreamParserFunc: "parseExportAssignment"},
	},

	// UnknownKeyword
	"unknown.type-space-and-satisfies": {
		{Production: "PredefinedType : unknown (Type-Space / Satisfies Constraint)", GrammarSpec: "TypeScript", UpstreamParserFunc: "parseKeywordTypeNode"},
	},
	"unknown.runtime-slot": {
		{Production: "PredefinedType : unknown (Unbounded Runtime Value Slot)", GrammarSpec: "TypeScript", UpstreamParserFunc: "parseKeywordTypeNode"},
	},

	// ThisKeyword
	"this.class-member": {
		{Production: "PrimaryExpression : this (Class Constructor / Field / Method)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseKeywordExpression"},
	},
	"this.outside-class": {
		{Production: "PrimaryExpression : this (Standalone Function / Dynamic Receiver)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseKeywordExpression"},
	},

	// TupleType
	"tuple-type.fixed-and-variadic": {
		{Production: "TupleType : [ TupleElementTypes ]", GrammarSpec: "TypeScript", UpstreamParserFunc: "parseTupleType"},
	},
	"tuple-type.empty": {
		{Production: "TupleType : [ ]", GrammarSpec: "TypeScript", UpstreamParserFunc: "parseTupleType"},
	},

	// LiteralType
	"literal-type.primitive-and-null": {
		{Production: "LiteralType : StringLiteral | NumericLiteral | BooleanLiteral | NullLiteral", GrammarSpec: "TypeScript", UpstreamParserFunc: "parseLiteralTypeNode"},
	},
	"literal-type.bigint": {
		{Production: "LiteralType : -? BigIntLiteral", GrammarSpec: "TypeScript", UpstreamParserFunc: "parseLiteralTypeNode"},
	},

	// YieldExpression
	"yield-expr.value-and-delegate": {
		{Production: "YieldExpression : yield *? AssignmentExpression?", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseYieldExpression"},
	},
	"yield-expr.next-arg": {
		{Production: "YieldExpression : Generator.next(value) Bidirectional Resume", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseYieldExpression"},
	},

	// SatisfiesExpression
	"satisfies-expr.typed-and-unknown": {
		{Production: "SatisfiesExpression : Expression satisfies Type", GrammarSpec: "TypeScript", UpstreamParserFunc: "parseBinaryExpressionRest"},
	},
	"satisfies-expr.any": {
		{Production: "SatisfiesExpression : Expression satisfies any", GrammarSpec: "TypeScript", UpstreamParserFunc: "parseBinaryExpressionRest"},
	},

	// DoStatement
	"do-stmt.function-block": {
		{Production: "DoWhileStatement : do Statement while ( Expression ) ; (Function / Block)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseDoStatement"},
	},
	"do-stmt.module-top-level": {
		{Production: "DoWhileStatement : do Statement while ( Expression ) ; (Module Top-Level)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseDoStatement"},
	},

	// WhileStatement
	"while-stmt.function-block": {
		{Production: "WhileStatement : while ( Expression ) Statement (Function / Block)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseWhileStatement"},
	},
	"while-stmt.module-top-level": {
		{Production: "WhileStatement : while ( Expression ) Statement (Module Top-Level)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseWhileStatement"},
	},

	// ThrowStatement
	"throw-stmt.error-instance": {
		{Production: "ThrowStatement : throw ErrorExpression ;", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseThrowStatement"},
	},
	"throw-stmt.non-error": {
		{Production: "ThrowStatement : throw NonErrorExpression ;", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseThrowStatement"},
	},

	// VariableDeclaration
	"var-decl.initialized": {
		{Production: "LexicalBinding : BindingIdentifierOrPattern TypeAnnotation? Initializer", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseVariableDeclaration"},
	},
	"var-decl.uninitialized-local": {
		{Production: "LexicalBinding : BindingIdentifier TypeAnnotation? (No Initializer)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseVariableDeclaration"},
	},

	// VariableDeclarationList
	"var-decl-list.single-and-using": {
		{Production: "BindingList : LexicalBinding | UsingDeclarationList", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseVariableDeclarationList"},
	},
	"var-decl-list.multi-non-using": {
		{Production: "BindingList : BindingList , LexicalBinding (Non-Using)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseVariableDeclarationList"},
	},

	// ModuleDeclaration
	"module-decl.namespace-and-ambient-types": {
		{Production: "NamespaceDeclaration : namespace IdentifierPath { NamespaceBody } | AmbientTypeModuleDeclaration", GrammarSpec: "TypeScript", UpstreamParserFunc: "parseModuleDeclaration"},
	},
	"module-decl.ambient-value": {
		{Production: "AmbientModuleDeclaration : declare (namespace | module) ... (Non-.d.ts Value)", GrammarSpec: "TypeScript", UpstreamParserFunc: "parseModuleDeclaration"},
	},

	// ImportDeclaration
	"import-decl.esm-and-type": {
		{Production: "ImportDeclaration : import type? ImportClause FromClause ; | import ModuleSpecifier ;", GrammarSpec: "TypeScript", UpstreamParserFunc: "parseImportDeclarationOrImportEqualsDeclaration"},
	},
	"import-decl.ambient-dts-value": {
		{Production: "ImportDeclaration : import ValueBinding from AmbientDtsModule ;", GrammarSpec: "TypeScript", UpstreamParserFunc: "parseImportDeclarationOrImportEqualsDeclaration"},
	},

	// NamespaceImport
	"namespace-import.static-member": {
		{Production: "NameSpaceImport : * as ImportedBinding (Static Member Resolution)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseNamespaceImport"},
	},
	"namespace-import.first-class-value": {
		{Production: "NameSpaceImport : * as ImportedBinding (First-Class Runtime Object)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseNamespaceImport"},
	},

	// EnumMember
	"enum-member.deterministic": {
		{Production: "EnumMember : PropertyName ( = ConstantLiteralExpression )?", GrammarSpec: "TypeScript", UpstreamParserFunc: "parseEnumMember"},
	},
	"enum-member.computed": {
		{Production: "EnumMember : PropertyName = ComputedExpression", GrammarSpec: "TypeScript", UpstreamParserFunc: "parseEnumMember"},
	},

	// ObjectKeyword
	"object-kw.type-space": {
		{Production: "PredefinedType : object (Type-Space Non-Primitive Constraint)", GrammarSpec: "TypeScript", UpstreamParserFunc: "parseKeywordTypeNode"},
	},
	"object-kw.runtime-slot": {
		{Production: "PredefinedType : object (Unbounded Runtime Value Slot)", GrammarSpec: "TypeScript", UpstreamParserFunc: "parseKeywordTypeNode"},
	},

	// PlusPlusToken
	"plus-plus.stmt-inc": {
		{Production: "UpdateExpression : ++ Operand | Operand ++ (Statement / ForUpdate)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseUpdateExpression"},
	},
	"plus-plus.value-inc": {
		{Production: "UpdateExpression : ++ Operand | Operand ++ (Value Position)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseUpdateExpression"},
	},

	// MinusMinusToken
	"minus-minus.stmt-dec": {
		{Production: "UpdateExpression : -- Operand | Operand -- (Statement / ForUpdate)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseUpdateExpression"},
	},
	"minus-minus.value-dec": {
		{Production: "UpdateExpression : -- Operand | Operand -- (Value Position)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseUpdateExpression"},
	},

	// MetaProperty
	"meta-prop.new-target": {
		{Production: "NewTarget : new . target (In Constructor)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseNewExpressionOrNewDotTarget"},
	},
	"meta-prop.import-meta-or-outside-ctor": {
		{Production: "MetaProperty : import . meta | new . target (Outside Constructor)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseNewExpressionOrNewDotTarget"},
	},

	// RegularExpressionLiteral
	"regex-literal.re2-flags": {
		{Production: "RegularExpressionLiteral : / RegularExpressionBody / RegularExpressionFlags (RE2 Stateless i/m/s)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseLiteralExpression"},
	},
	"regex-literal.unsupported-flags": {
		{Production: "RegularExpressionLiteral : / RegularExpressionBody / RegularExpressionFlags (Stateful / Non-RE2 Flags)", GrammarSpec: "ECMA-262", UpstreamParserFunc: "parseLiteralExpression"},
	},
}

// parseUpstreamParserMethods 使用 go/parser 解析上游 typescript-go internal/parser/parser.go，
// 返回 *Parser 接收器上的全部方法名集合，用于校验 GrammarProductionRef.UpstreamParserFunc 的真实性。
func parseUpstreamParserMethods(absPath string) (map[string]bool, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, absPath, nil, 0)
	if err != nil {
		return nil, fmt.Errorf("解析上游解析器源码 %s 失败: %w", absPath, err)
	}
	methods := make(map[string]bool)
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || fn.Name == nil {
			continue
		}
		methods[fn.Name.Name] = true
	}
	return methods, nil
}

// validateAndAttachProductions 将上游语法产生式映射挂载到每条 GrammarForm，并执行严格门禁：
//  1. 每条 GrammarForm 必须至少绑定 1 条上游语法产生式；
//  2. 每条映射的 Production / GrammarSpec / UpstreamParserFunc 均不能为空；
//  3. 在 live-upstream 模式下，强制通过 go/parser AST 核验 UpstreamParserFunc 真实存在于
//     .work/frontend/typescript-go/internal/parser/parser.go；
//  4. formProductions 中不得残留指向未知 Form ID 的孤立条目。
func validateAndAttachProductions(root string, opts BuildOptions, nodes []NodeEntry) (ProductionSummary, error) {
	var upstreamMethods map[string]bool
	if !opts.BaselineOnly {
		parserPath := filepath.Join(root, ".work", "frontend", "typescript-go", "internal", "parser", "parser.go")
		parsed, err := parseUpstreamParserMethods(parserPath)
		if err != nil {
			return ProductionSummary{}, err
		}
		upstreamMethods = parsed
	}

	seenFormIDs := make(map[string]bool)
	uniqueProds := make(map[string]bool)
	verifiedFuncs := make(map[string]bool)

	var summary ProductionSummary
	for ni := range nodes {
		for fi := range nodes[ni].Forms {
			f := &nodes[ni].Forms[fi]
			seenFormIDs[f.ID] = true

			prods, ok := formProductions[f.ID]
			if !ok || len(prods) == 0 {
				return ProductionSummary{}, fmt.Errorf("GrammarForm %s (%s) 缺少上游语法产生式映射", f.ID, nodes[ni].Name)
			}

			for _, p := range prods {
				if strings.TrimSpace(p.Production) == "" {
					return ProductionSummary{}, fmt.Errorf("GrammarForm %s 存在空的 Production 映射", f.ID)
				}
				if p.GrammarSpec != "ECMA-262" && p.GrammarSpec != "TypeScript" {
					return ProductionSummary{}, fmt.Errorf("GrammarForm %s 的 GrammarSpec %q 非法（仅允许 ECMA-262 或 TypeScript）", f.ID, p.GrammarSpec)
				}
				if p.UpstreamParserFunc == "" {
					return ProductionSummary{}, fmt.Errorf("GrammarForm %s 缺少 UpstreamParserFunc 引用", f.ID)
				}
				if upstreamMethods != nil && !upstreamMethods[p.UpstreamParserFunc] {
					return ProductionSummary{}, fmt.Errorf("GrammarForm %s 引用的上游解析方法 %s 在 typescript-go parser.go 中不存在", f.ID, p.UpstreamParserFunc)
				}
				uniqueProds[p.GrammarSpec+"::"+p.Production] = true
				verifiedFuncs[p.UpstreamParserFunc] = true
				summary.TotalMappings++
			}

			f.Productions = prods
			summary.FormsWithProductions++
		}
	}

	for id := range formProductions {
		if !seenFormIDs[id] {
			return ProductionSummary{}, fmt.Errorf("formProductions 包含孤立或未知的 Form ID %q", id)
		}
	}

	summary.UniqueProductions = len(uniqueProds)
	summary.VerifiedParserFuncs = len(verifiedFuncs)
	return summary, nil
}
