package ids

// Typed identifier wrappers. The compiler refuses to pass a CardID where a
// CustomerID is expected, eliminating an entire class of mix-ups.

type CustomerID string
type LegalEntityID string
type UserID string
type MembershipID string
type EntityAccessID string
type OperatorID string

type AccountID string
type TransactionID string
type EntryID string
type HoldID string

type CardID string
type BankAccountID string
type TransferID string
type BankLinkID string
type KYCInquiryID string

type CaseID string
type ApplicationID string
type BillID string
type VendorID string
type ContactID string
type ActivityID string
type PipelineTransitionID string
type MerchantID string
type ApprovalID string
type BudgetID string
type ExpenseID string
type UnderwritingID string

type IdempotencyKey string

// Constructors. Each is a thin wrapper around New(prefix) to keep the type
// system honest at the call site.

func NewCustomerID() CustomerID         { return CustomerID(New(PrefixCustomer)) }
func NewLegalEntityID() LegalEntityID   { return LegalEntityID(New(PrefixEntity)) }
func NewUserID() UserID                 { return UserID(New(PrefixUser)) }
func NewMembershipID() MembershipID     { return MembershipID(New(PrefixMembership)) }
func NewEntityAccessID() EntityAccessID { return EntityAccessID(New(PrefixEntityAcc)) }
func NewOperatorID() OperatorID         { return OperatorID(New(PrefixOperator)) }

func NewAccountID() AccountID         { return AccountID(New(PrefixAccount)) }
func NewTransactionID() TransactionID { return TransactionID(New(PrefixTransaction)) }
func NewEntryID() EntryID             { return EntryID(New(PrefixEntry)) }
func NewHoldID() HoldID               { return HoldID(New(PrefixHold)) }

func NewCardID() CardID               { return CardID(New(PrefixCard)) }
func NewBankAccountID() BankAccountID { return BankAccountID(New(PrefixBankAccount)) }
func NewTransferID() TransferID       { return TransferID(New(PrefixTransfer)) }
func NewBankLinkID() BankLinkID       { return BankLinkID(New(PrefixBankLink)) }
func NewKYCInquiryID() KYCInquiryID   { return KYCInquiryID(New(PrefixKYC)) }

func NewCaseID() CaseID               { return CaseID(New(PrefixCase)) }
func NewApplicationID() ApplicationID { return ApplicationID(New(PrefixApplication)) }
func NewBillID() BillID               { return BillID(New(PrefixBill)) }
func NewVendorID() VendorID           { return VendorID(New(PrefixVendor)) }
func NewContactID() ContactID         { return ContactID(New(PrefixContact)) }
func NewActivityID() ActivityID       { return ActivityID(New(PrefixActivity)) }
func NewPipelineTransitionID() PipelineTransitionID {
	return PipelineTransitionID(New(PrefixPipeline))
}
func NewMerchantID() MerchantID         { return MerchantID(New(PrefixMerchant)) }
func NewApprovalID() ApprovalID         { return ApprovalID(New(PrefixApproval)) }
func NewBudgetID() BudgetID             { return BudgetID(New(PrefixBudget)) }
func NewExpenseID() ExpenseID           { return ExpenseID(New(PrefixExpense)) }
func NewUnderwritingID() UnderwritingID { return UnderwritingID(New(PrefixUnderwrite)) }
