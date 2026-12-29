package com.github.misal1337.uniwake;

// Checks a PC's certificate against the authorities this device trusts (Android's own and those the
// user installed), as a browser would. FreeRDP can't: it looks for them in OpenSSL's folders.

import java.io.ByteArrayInputStream;
import java.nio.charset.StandardCharsets;
import java.security.KeyStore;
import java.security.MessageDigest;
import java.security.cert.CertificateExpiredException;
import java.security.cert.CertificateFactory;
import java.security.cert.CertificateNotYetValidException;
import java.security.cert.X509Certificate;

import javax.net.ssl.TrustManager;
import javax.net.ssl.TrustManagerFactory;
import javax.net.ssl.X509TrustManager;

final class RdpCertificate {
    String fingerprint = "";
    String names = "";
    String problem; // null: trusted

    // pem: the PC's certificate followed by the rest of its chain.
    RdpCertificate(String pem, boolean otherName) {
        try {
            X509Certificate[] chain = CertificateFactory.getInstance("X.509")
                    .generateCertificates(new ByteArrayInputStream(pem.getBytes(StandardCharsets.US_ASCII))).toArray(new X509Certificate[0]);
            X509Certificate c = chain[0];
            StringBuilder fp = new StringBuilder();
            for (byte b : MessageDigest.getInstance("SHA-256").digest(c.getEncoded())) fp.append(fp.length() > 0 ? ":" : "").append(String.format("%02x", b));
            fingerprint = fp.toString();
            names = c.getSubjectX500Principal().getName();
            try {
                c.checkValidity();
                trust(chain, c.getPublicKey().getAlgorithm());
                if (otherName) problem = "The PC's certificate is valid, but made for another address than the one saved for this PC.";
            } catch (CertificateExpiredException e) {
                problem = "The PC's certificate has expired.";
            } catch (CertificateNotYetValidException e) {
                problem = "The PC's certificate isn't valid yet. Check the date on this device and on the PC.";
            } catch (Exception e) {
                problem = c.getSubjectX500Principal().equals(c.getIssuerX500Principal())
                        ? "The PC uses a certificate it made itself, as Windows does unless you install one, so this device can't check it."
                        : "The PC's certificate comes from an authority this device doesn't know.";
            }
        } catch (Exception e) {
            problem = "The PC's certificate can't be read.";
        }
    }

    private static void trust(X509Certificate[] chain, String type) throws Exception {
        KeyStore ks = KeyStore.getInstance("AndroidCAStore");
        ks.load(null);
        TrustManagerFactory f = TrustManagerFactory.getInstance(TrustManagerFactory.getDefaultAlgorithm());
        f.init(ks);
        for (TrustManager t : f.getTrustManagers()) {
            if (t instanceof X509TrustManager) {
                ((X509TrustManager) t).checkServerTrusted(chain, type);
                return;
            }
        }
        throw new IllegalStateException("no trust manager");
    }
}
