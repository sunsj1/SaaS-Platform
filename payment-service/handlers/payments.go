package handlers

import (
	"encoding/json"
	"fmt"
	"io/ioutil"
	"log"
	"net/http"

	"time"

	"github.com/gorilla/mux"
	"go.mongodb.org/mongo-driver/bson/primitive"

	"payment-service/controllers"
	"payment-service/models"
)

// Response is a generic response structure
type Response struct {
	Success bool        `json:"success"`
	Message string      `json:"message,omitempty"`
	Data    interface{} `json:"data,omitempty"`
}

// CreateCheckoutSessionRequest represents the request body for creating a checkout session
type CreateCheckoutSessionRequest struct {
	UserID     string `json:"user_id"`
	PlanID     string `json:"plan_id"`
	Amount     int64  `json:"amount"` // Amount in cents
	SuccessURL string `json:"success_url"`
	CancelURL  string `json:"cancel_url"`
}

// ManualPaymentRequest represents the request body for creating a manual payment
type ManualPaymentRequest struct {
	UserID        string  `json:"user_id"`
	PlanID        string  `json:"plan_id"`
	Amount        float64 `json:"amount"`
	PaymentMethod string  `json:"payment_method"`
	PaidAt        string  `json:"paid_at,omitempty"` // ISO format date string
}

// CreateCheckoutSessionHandler creates a Stripe checkout session
func CreateCheckoutSessionHandler(w http.ResponseWriter, r *http.Request) {
	var req CreateCheckoutSessionRequest
	
	// Parse request body
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	
	// Validate required fields
	if req.UserID == "" || req.PlanID == "" || req.Amount <= 0 {
		http.Error(w, "Missing required fields", http.StatusBadRequest)
		return
	}
	
	// Create checkout session
	session, err := controllers.CreateCheckoutSession(
		req.UserID,
		req.PlanID,
		req.Amount,
		req.SuccessURL,
		req.CancelURL,
	)
	
	if err != nil {
		http.Error(w, "Failed to create checkout session: "+err.Error(), http.StatusInternalServerError)
		return
	}
	
	// Check if a payment already exists for this user and plan with pending status
	existingPayment, err := models.FindLatestPendingPaymentByUserAndPlan(req.UserID, req.PlanID)
	if err == nil {
		// Payment exists, update it
		existingPayment.StripePaymentID = session.ID
		existingPayment.Amount = float64(req.Amount) / 100
		existingPayment.PaidAt = time.Now()
		existingPayment.UpdatedAt = time.Now()
		
		err = existingPayment.Update()
		if err != nil {
			log.Printf("Failed to update existing payment record: %v", err)
			// Continue anyway, don't return error to client
		} else {
			log.Printf("Updated existing payment record for session %s", session.ID)
		}
	} else {
		// Create a new payment record
		payment := &models.Payment{
			UserID:          req.UserID,
			PlanID:          req.PlanID,
			Amount:          float64(req.Amount) / 100,
			Status:          "pending",
			StripePaymentID: session.ID,
			PaymentMethod:   "card",
			PaidAt:          time.Now(),
			Metadata: map[string]string{
				"checkout_session_id": session.ID,
			},
		}

		_, err = payment.Create()
		if err != nil {
			log.Printf("Failed to create payment record: %v", err)
			// Continue anyway, don't return error to client
		}
	}
	
	// Return checkout URL
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(Response{
		Success: true,
		Data: map[string]string{
			"checkout_url": session.URL,
			"session_id":   session.ID,
		},
	})
}

// StripeWebhookHandler processes Stripe webhook events
func StripeWebhookHandler(w http.ResponseWriter, r *http.Request) {
	// Read request body
	payload, err := ioutil.ReadAll(r.Body)
	if err != nil {
		log.Printf("Failed to read webhook request body: %v", err)
		http.Error(w, "Failed to read request body", http.StatusBadRequest)
		return
	}
	
	// Get Stripe signature from header
	signature := r.Header.Get("Stripe-Signature")
	if signature == "" {
		log.Printf("Missing Stripe-Signature header")
		http.Error(w, "Missing Stripe-Signature header", http.StatusBadRequest)
		return
	}
	
	// Process webhook event
	err = controllers.HandleStripeWebhook(payload, signature)
	if err != nil {
		log.Printf("Failed to process webhook: %v", err)
		http.Error(w, "Failed to process webhook: "+err.Error(), http.StatusBadRequest)
		return
	}
	
	// Return success response
	log.Printf("Webhook processed successfully")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("Webhook received"))
}

// GetAllPaymentsHandler retrieves all payment records with optional filtering
func GetAllPaymentsHandler(w http.ResponseWriter, r *http.Request) {
	// Get query parameters for filtering
	userID := r.URL.Query().Get("user_id")
	planID := r.URL.Query().Get("plan_id")
	
	// Retrieve payments
	payments, err := models.FindAllPayments(userID, planID)
	if err != nil {
		http.Error(w, "Failed to retrieve payments: "+err.Error(), http.StatusInternalServerError)
		return
	}
	
	// Return payments
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(Response{
		Success: true,
		Data:    payments,
	})
}

// GetPaymentByIDHandler retrieves a single payment by ID
func GetPaymentByIDHandler(w http.ResponseWriter, r *http.Request) {
	// Get payment ID from URL
	vars := mux.Vars(r)
	id := vars["id"]
	
	// Retrieve payment
	payment, err := models.FindPaymentByID(id)
	if err != nil {
		http.Error(w, "Payment not found", http.StatusNotFound)
		return
	}
	
	// Return payment
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(Response{
		Success: true,
		Data:    payment,
	})
}

// CreateManualPaymentHandler creates a manual payment record
func CreateManualPaymentHandler(w http.ResponseWriter, r *http.Request) {
	var req ManualPaymentRequest
	
	// Parse request body
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	
	// Validate required fields
	if req.UserID == "" || req.PlanID == "" || req.Amount <= 0 || req.PaymentMethod == "" {
		http.Error(w, "Missing required fields", http.StatusBadRequest)
		return
	}
	
	// Parse paid_at date if provided, otherwise use current time
	paidAt := time.Now()
	if req.PaidAt != "" {
		parsedTime, err := time.Parse(time.RFC3339, req.PaidAt)
		if err != nil {
			http.Error(w, "Invalid paid_at date format. Use ISO format (YYYY-MM-DDTHH:MM:SSZ)", http.StatusBadRequest)
			return
		}
		paidAt = parsedTime
	}
	
	// Create manual payment record
	payment := &models.Payment{
		UserID:          req.UserID,
		PlanID:          req.PlanID,
		Amount:          req.Amount,
		Status:          "succeeded",
		StripePaymentID: "manual_" + primitive.NewObjectID().Hex(),
		PaymentMethod:   req.PaymentMethod,
		PaidAt:          paidAt,
	}
	
	result, err := payment.Create()
	if err != nil {
		http.Error(w, "Failed to create payment: "+err.Error(), http.StatusInternalServerError)
		return
	}
	
	// Return created payment
	payment.ID = result.InsertedID.(primitive.ObjectID)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(Response{
		Success: true,
		Message: "Manual payment created successfully",
		Data:    payment,
	})
}

// DeletePaymentByIDHandler deletes a payment by ID
func DeletePaymentByIDHandler(w http.ResponseWriter, r *http.Request) {
	// Get payment ID from URL
	vars := mux.Vars(r)
	id := vars["id"]
	
	// Delete payment
	err := models.DeletePaymentByID(id)
	if err != nil {
		http.Error(w, "Failed to delete payment: "+err.Error(), http.StatusInternalServerError)
		return
	}
	
	// Return success response
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(Response{
		Success: true,
		Message: "Payment deleted successfully",
	})
}

// DeleteAllPaymentsHandler deletes all payments
func DeleteAllPaymentsHandler(w http.ResponseWriter, r *http.Request) {
	// Delete all payments
	count, err := models.DeleteAllPayments()
	if err != nil {
		http.Error(w, "Failed to delete payments: "+err.Error(), http.StatusInternalServerError)
		return
	}
	
	// Return success response
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(Response{
		Success: true,
		Message: fmt.Sprintf("%d payments deleted successfully", count),
	})
}

// CleanupDuplicatePaymentsHandler cleans up duplicate payments
func CleanupDuplicatePaymentsHandler(w http.ResponseWriter, r *http.Request) {
	count, err := models.CleanupDuplicatePayments()
	if err != nil {
		http.Error(w, "Failed to cleanup payments: "+err.Error(), http.StatusInternalServerError)
		return
	}
	
	// Return success response
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(Response{
		Success: true,
		Message: fmt.Sprintf("%d duplicate payments cleaned up", count),
	})
}

// GetLatestPaymentStatusHandler gets the latest status of a payment
func GetLatestPaymentStatusHandler(w http.ResponseWriter, r *http.Request) {
	// Get payment ID from URL
	vars := mux.Vars(r)
	id := vars["id"]
	
	// Get payment
	payment, err := models.FindPaymentByID(id)
	if err != nil {
		http.Error(w, "Payment not found", http.StatusNotFound)
		return
	}
	
	// Return payment status
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(Response{
		Success: true,
		Data: map[string]string{
			"id":     payment.ID.Hex(),
			"status": payment.Status,
		},
	})
}

// CleanupDuplicatePaymentsByTransactionHandler cleans up duplicate payments for the same transaction
func CleanupDuplicatePaymentsByTransactionHandler(w http.ResponseWriter, r *http.Request) {
	count, err := models.CleanupDuplicatePaymentsByTransaction()
	if err != nil {
		http.Error(w, "Failed to cleanup payments: "+err.Error(), http.StatusInternalServerError)
		return
	}
	
	// Return success response
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(Response{
		Success: true,
		Message: fmt.Sprintf("%d duplicate payments cleaned up", count),
	})
}