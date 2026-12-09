package payment

type domesticPaymentAmount struct {
	Amount   string `json:"Amount"`
	Currency string `json:"Currency"`
}

type domesticCreditorAccount struct {
	SchemeName     string `json:"SchemeName"`
	Identification string `json:"Identification"`
	Name           string `json:"Name"`
}

type domesticRemittance struct {
	Unstructured []string `json:"Unstructured"`
}

type domesticPaymentInitiation struct {
	InstructionIdentification string                  `json:"InstructionIdentification"`
	EndToEndIdentification    string                  `json:"EndToEndIdentification"`
	InstructedAmount          domesticPaymentAmount   `json:"InstructedAmount"`
	CreditorAccount           domesticCreditorAccount `json:"CreditorAccount"`
	RemittanceInformation     *domesticRemittance     `json:"RemittanceInformation,omitempty"`
}

type domesticPaymentData struct {
	ConsentID  string                    `json:"ConsentId"`
	Initiation domesticPaymentInitiation `json:"Initiation"`
}

type domesticPaymentRisk struct {
	PaymentContextCode string `json:"PaymentContextCode"`
}

type domesticPaymentRequest struct {
	Data domesticPaymentData `json:"Data"`
	Risk domesticPaymentRisk `json:"Risk"`
}

type domesticPaymentResponse struct {
	Data struct {
		DomesticPaymentID string `json:"DomesticPaymentId"`
		ConsentID         string `json:"ConsentId"`
		Status            string `json:"Status"`
		StatusReason      []struct {
			Description string `json:"StatusReasonDescription"`
		} `json:"StatusReason"`
	} `json:"Data"`
}
