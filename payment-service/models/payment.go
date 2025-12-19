package models

import (
	"context"
	"log"
	"sort"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"payment-service/utils"
)

type Payment struct {
	ID              primitive.ObjectID `bson:"_id,omitempty" json:"id,omitempty"`
	UserID          string             `bson:"user_id" json:"user_id"`
	PlanID          string             `bson:"plan_id" json:"plan_id"`
	Amount          float64            `bson:"amount" json:"amount"`
	Status          string             `bson:"status" json:"status"` // succeeded, refunded, failed
	StripePaymentID string             `bson:"stripe_payment_id" json:"stripe_payment_id"`
	PaymentMethod   string             `bson:"payment_method" json:"payment_method"`
	PaidAt          time.Time          `bson:"paid_at" json:"paid_at"`
	CreatedAt       time.Time          `bson:"created_at" json:"created_at"`
	UpdatedAt       time.Time          `bson:"updated_at" json:"updated_at"`
	Metadata        map[string]string  `bson:"metadata,omitempty" json:"metadata,omitempty"`
}

// GetPaymentsCollection returns the payments collection
func GetPaymentsCollection() *mongo.Collection {
	return utils.GetCollection("payments")
}

// CreatePayment inserts a new payment record into the database
func (p *Payment) Create() (*mongo.InsertOneResult, error) {
	p.CreatedAt = time.Now()
	p.UpdatedAt = time.Now()
	
	return GetPaymentsCollection().InsertOne(context.Background(), p)
}

// Update updates an existing payment record
func (p *Payment) Update() error {
	// Set updated_at timestamp
	p.UpdatedAt = time.Now()
	
	// Create a copy of the payment without the ID field
	updateData := bson.M{
		"user_id":           p.UserID,
		"plan_id":           p.PlanID,
		"amount":            p.Amount,
		"status":            p.Status,
		"stripe_payment_id": p.StripePaymentID,
		"payment_method":    p.PaymentMethod,
		"paid_at":           p.PaidAt,
		"updated_at":        p.UpdatedAt,
	}
	
	// Add metadata if it exists
	if p.Metadata != nil {
		updateData["metadata"] = p.Metadata
	}
	
	// Create the update document
	update := bson.M{
		"$set": updateData,
	}
	
	// Execute the update
	filter := bson.M{"_id": p.ID}
	_, err := GetPaymentsCollection().UpdateOne(context.Background(), filter, update)
	return err
}

// FindPaymentByStripeID finds a payment by its Stripe payment ID
func FindPaymentByStripeID(stripeID string) (*Payment, error) {
	var payment Payment
	
	filter := bson.M{"stripe_payment_id": stripeID}
	err := GetPaymentsCollection().FindOne(context.Background(), filter).Decode(&payment)
	
	return &payment, err
}

// FindPaymentByID finds a payment by its MongoDB ID
func FindPaymentByID(id string) (*Payment, error) {
	var payment Payment
	
	objectID, err := primitive.ObjectIDFromHex(id)
	if err != nil {
		return nil, err
	}
	
	filter := bson.M{"_id": objectID}
	err = GetPaymentsCollection().FindOne(context.Background(), filter).Decode(&payment)
	
	return &payment, err
}

// FindAllPayments retrieves all payments with optional filtering
func FindAllPayments(userID, planID string) ([]*Payment, error) {
	var payments []*Payment
	
	filter := bson.M{}
	if userID != "" {
		filter["user_id"] = userID
	}
	if planID != "" {
		filter["plan_id"] = planID
	}
	
	opts := options.Find().SetSort(bson.M{"created_at": -1})
	
	log.Printf("Finding payments with filter: %v", filter)
	cursor, err := GetPaymentsCollection().Find(context.Background(), filter, opts)
	if err != nil {
		log.Printf("Error finding payments: %v", err)
		return nil, err
	}
	defer cursor.Close(context.Background())
	
	for cursor.Next(context.Background()) {
		var payment Payment
		if err := cursor.Decode(&payment); err != nil {
			return nil, err
		}
		payments = append(payments, &payment)
	}
	
	return payments, nil
}

// FindPaymentBySessionID finds a payment by its Stripe session ID
func FindPaymentBySessionID(sessionID string) (*Payment, error) {
	var payment Payment
	
	filter := bson.M{"stripe_payment_id": sessionID}
	err := GetPaymentsCollection().FindOne(context.Background(), filter).Decode(&payment)
	
	return &payment, err
}

// FindPaymentByCheckoutSessionID finds a payment by checkout session ID stored in metadata
func FindPaymentByCheckoutSessionID(sessionID string) (*Payment, error) {
	var payment Payment
	
	// First try to find by the session ID directly (for older records)
	filter := bson.M{"stripe_payment_id": sessionID}
	err := GetPaymentsCollection().FindOne(context.Background(), filter).Decode(&payment)
	if err == nil {
		return &payment, nil
	}
	
	// If not found, return error
	return nil, err
}

// FindPaymentByCheckoutSessionIDInMetadata finds a payment by checkout session ID in metadata
func FindPaymentByCheckoutSessionIDInMetadata(sessionID string) (*Payment, error) {
	var payment Payment
	
	filter := bson.M{"metadata.checkout_session_id": sessionID}
	err := GetPaymentsCollection().FindOne(context.Background(), filter).Decode(&payment)
	
	return &payment, err
}

// DeletePaymentByID deletes a payment by its MongoDB ID
func DeletePaymentByID(id string) error {
	objectID, err := primitive.ObjectIDFromHex(id)
	if err != nil {
		return err
	}
	
	filter := bson.M{"_id": objectID}
	_, err = GetPaymentsCollection().DeleteOne(context.Background(), filter)
	return err
}

// DeleteAllPayments deletes all payments and returns the count of deleted documents
func DeleteAllPayments() (int64, error) {
	result, err := GetPaymentsCollection().DeleteMany(context.Background(), bson.M{})
	if err != nil {
		return 0, err
	}
	
	return result.DeletedCount, nil
}

// CleanupDuplicatePayments finds and removes duplicate payments
func CleanupDuplicatePayments() (int64, error) {
	// Find all payments
	payments, err := FindAllPayments("", "")
	if err != nil {
		return 0, err
	}
	
	// Map to track payment IDs by stripe payment ID
	paymentMap := make(map[string][]primitive.ObjectID)
	
	// Group payments by stripe payment ID
	for _, payment := range payments {
		paymentMap[payment.StripePaymentID] = append(paymentMap[payment.StripePaymentID], payment.ID)
	}
	
	// Delete duplicates (keep the most recent one)
	var totalDeleted int64
	for stripeID, ids := range paymentMap {
		if len(ids) > 1 {
			// Sort IDs by creation time (newest first)
			sort.Slice(ids, func(i, j int) bool {
				return ids[i].Timestamp().After(ids[j].Timestamp())
			})
			
			// Keep the newest one, delete the rest
			for i := 1; i < len(ids); i++ {
				err := DeletePaymentByID(ids[i].Hex())
				if err == nil {
					totalDeleted++
				}
			}
			
			log.Printf("Cleaned up %d duplicate payments for Stripe ID: %s", len(ids)-1, stripeID)
		}
	}
	
	return totalDeleted, nil
}

// FindLatestPendingPaymentByUserAndPlan finds the most recent pending payment for a user and plan
func FindLatestPendingPaymentByUserAndPlan(userID, planID string) (*Payment, error) {
	var payment Payment
	
	filter := bson.M{
		"user_id": userID,
		"plan_id": planID,
		"status": "pending",
	}
	
	// Sort by creation time descending to get the most recent one
	opts := options.FindOne().SetSort(bson.M{"created_at": -1})
	
	err := GetPaymentsCollection().FindOne(context.Background(), filter, opts).Decode(&payment)
	return &payment, err
}

// CleanupDuplicatePaymentsByTransaction finds and removes duplicate payments for the same transaction
func CleanupDuplicatePaymentsByTransaction() (int64, error) {
	// Find all payments
	payments, err := FindAllPayments("", "")
	if err != nil {
		return 0, err
	}
	
	// Group payments by payment intent ID (the actual transaction ID)
	paymentsByIntentID := make(map[string][]*Payment)
	for _, payment := range payments {
		// Skip payments with session IDs (they're not duplicates)
		if !strings.HasPrefix(payment.StripePaymentID, "cs_") && 
		   !strings.HasPrefix(payment.StripePaymentID, "manual_") {
			paymentsByIntentID[payment.StripePaymentID] = append(paymentsByIntentID[payment.StripePaymentID], payment)
		}
	}
	
	// For each group of payments with the same payment intent ID,
	// keep only one record (preferring succeeded over pending)
	var totalDeleted int64
	for intentID, paymentGroup := range paymentsByIntentID {
		if len(paymentGroup) <= 1 {
			continue // No duplicates
		}
		
		// Find the payment with "succeeded" status
		var succeededPayment *Payment
		var mostRecentPayment *Payment
		mostRecentTime := time.Time{}
		
		for _, p := range paymentGroup {
			// Track the most recent payment
			if p.UpdatedAt.After(mostRecentTime) {
				mostRecentTime = p.UpdatedAt
				mostRecentPayment = p
			}
			
			// Track the succeeded payment
			if p.Status == "succeeded" {
				succeededPayment = p
			}
		}
		
		// Determine which payment to keep
		var paymentToKeep *Payment
		if succeededPayment != nil {
			paymentToKeep = succeededPayment
		} else {
			paymentToKeep = mostRecentPayment
		}
		
		// Delete all other payments with the same payment intent ID
		for _, p := range paymentGroup {
			if p.ID != paymentToKeep.ID {
				err := DeletePaymentByID(p.ID.Hex())
				if err == nil {
					totalDeleted++
				}
			}
		}
		
		log.Printf("Cleaned up %d duplicate payments for payment intent ID: %s", len(paymentGroup)-1, intentID)
	}
	
	return totalDeleted, nil
} 